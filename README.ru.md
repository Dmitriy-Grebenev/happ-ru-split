# happ-ru-split

**Русские IPv4/IPv6-подсети идут напрямую, минуя TUN-туннель [Happ](https://happ.info/) — всё
остальное идёт через туннель.** Российские сайты больше не ходят через зарубежный
прокси, а в ядро Xray внутри Happ не загружаются тысячи маршрутов.

[English version](README.md)

<p align="center">
  <img src="docs/screenshot.png" width="420" alt="Окно Happ RU Split">
</p>

## Как это работает

TUN-режим Happ (ядро Xray) ставит маршруты по умолчанию в интерфейс `happ-xray`
(`0.0.0.0/1` + `128.0.0.0/1` и их IPv6-аналоги), поэтому каждый пакет уходит через
прокси. Этот демон сохраняет такое поведение для всего, **кроме** российских
диапазонов, добавляя более конкретные маршруты через физический шлюз:

```
ip -4 route replace <ru-префикс> via <физический шлюз> dev <физический интерфейс> proto 66
ip -6 route replace <ru-префикс> via <физический шлюз6> dev <физический интерфейс> proto 66
```

1. Демон ждёт появления TUN-интерфейса Happ (`happ-xray`, `happ-tun`, `happ-wg`),
   пока запущен процесс ядра Happ. Нет TUN — нет маршрутов, ядро не трогается.
2. Когда TUN появился, все российские префиксы отдаются одному процессу `ip -batch`
   (метка `proto 66`, ~0.35 с на ~8.7k IPv4-префиксов). Каждый префикс конкретнее
   маршрутов Happ `/1`, поэтому ядро выбирает физический маршрут уже при первом
   поиске — вместе с правильным адресом источника.
3. IPv6 работает так же и применяется автоматически, **если есть физический IPv6
   default-маршрут** (в списке 2 160 российских IPv6-префиксов). На IPv4-only
   подключении обходится только IPv4.
4. Когда TUN пропал (Happ отключился / ядро остановилось), маршруты удаляются
   (`ip route flush proto 66` для обоих семейств).
5. Изменения отслеживаются по дешёвому состоянию ОС (`/sys/class/net`,
   `/proc/net/route`, `/proc/net/ipv6_route`, mtime списков).

Всё **событийно**: наблюдатель раз в секунду применяет маршруты только когда TUN или
физический шлюз реально поменялись, плюс страховочный reconcile раз в 30 секунд.

Это чисто IP-разделение (как `AllowedIPs` в AmneziaWG), а не по доменам: `.ru`-сайты
за зарубежным CDN идут через туннель, зарубежные сайты в России — напрямую. Профили
маршрутизации Happ не трогаются.

## Графический интерфейс и простой переключатель

Откройте **Happ RU Split** в меню приложений (или выполните `happ-ru-split gui`).
Окно монохромное, в стиле Happ, показывает состояние в реальном времени (туннель
Happ, физический шлюз, число IPv4/IPv6-префиксов, состояние службы, дату списка) и
содержит один минималистичный переключатель:

- **включено** — фоновая служба включена и работает; российские IPv4/IPv6-адреса идут
  напрямую, всё остальное — через туннель Happ;
- **выключено** — служба отключена и остановлена, её маршруты удалены, весь трафик
  идёт через Happ.

Возможности:

- **polkit** (`pkexec`) — обычный пользователь просто подтверждает системный запрос
  пароля; терминал не нужен. Выбор сохраняется после перезагрузки.
- **RU / EN** — язык интерфейса определяется по локали и переключается в футере.
- Кнопка **«Обновить»** с датой последнего обновления списка (запускает
  `update-cidrs` через polkit).
- Уведомления на рабочем столе при включении/выключении разделения (`notify-send`).
- Если Happ ещё не подключён, окно показывает «Ожидание Happ», и разделение
  включится само, как только появится туннель.

`sudo ./install.sh` добавляет пункт меню, иконку и polkit-политику — больше ничего
настраивать не нужно.

## Статус

| Платформа | Статус |
| --- | --- |
| Linux (iproute2, IPv4 + IPv6) | ✅ работает, есть netns-интеграционный тест |
| Windows (маршруты IPv4; WFP пока нет) | ⚠️ базовый код, **на Windows не тестировался** (написан на Linux) |
| macOS / Android | пока не планируется |

## Windows (экспериментально, не тестировалось)

> **Внимание:** версия для Windows была написана на Linux, собрана кросс-компиляцией
> (`GOOS=windows`) и **ни разу не запускалась на настоящей Windows**. Проверить её в
> Windows-контейнере под Linux тоже невозможно (Windows-контейнерам нужно ядро
> Windows). Это базовый каркас, который нужно допилить и отладить на Windows.

Что уже есть в `internal/backend/windows` / `internal/sys/windows.go`:

- определение TUN-адаптера Happ по имени (`happ-*` / содержит `happ` + `tun`,
  `xray`, `wg`; переопределяется через `HAPP_RU_SPLIT_IFACE=<имя адаптера>`);
- физический шлюз по умолчанию из `route.exe print -4`;
- пакет более конкретных IPv4-маршрутов через физический шлюз, сгенерированный
  скриптом для `netsh -f` (`interface ipv4 add route prefix=...`);
- список добавленных маршрутов хранится в
  `%ProgramData%\happ-ru-split\applied_routes.txt` и используется для `cleanup` / `status`.

Что осталось доделать на Windows: WFP-разрешения для leak protection Happ, проверка
синтаксиса `netsh` на живой Windows, служба/установщик Windows, IPv6-маршруты,
проверка процесса ядра Happ и тесты. Пакеты в `packaging/` пока только для Linux.

## Требования

- Linux с **systemd** и `ip` из iproute2 (nftables не нужен);
- десктопный [Happ](https://github.com/Happ-proxy/happ-desktop), включённый **TUN-режим**;
- root для systemd-юнита (юнит захарднен: только `CAP_NET_ADMIN`, read-only система,
  приватные tmp/devices, ограниченные address families);
- для GUI: графическая сессия (X11 или Wayland) с библиотеками EGL/Wayland/X11;
  опционально `libnotify` для уведомлений;
- для сборки из исходников: Go 1.24+ и dev-пакеты из раздела [Сборка](#сборка).

## Установка

### Однострочный установщик (скачивает последний релиз)

```sh
curl -fsSL https://raw.githubusercontent.com/Dmitriy-Grebenev/happ-ru-split/main/install.sh | sudo bash
```

Скачивает релизный архив `happ-ru-split-linux-<arch>.tar.gz` и ставит всё — компилятор
Go не нужен.

### Из git-клона (при необходимости соберёт из исходников)

```sh
git clone https://github.com/Dmitriy-Grebenev/happ-ru-split.git
cd happ-ru-split
make build
sudo ./install.sh
```

### Пакеты (GitHub Releases)

Каждый тег публикует:

- `happ-ru-split_<ver>_amd64.deb`, `happ-ru-split_<ver>_arm64.deb` (Debian/Ubuntu)
- `happ-ru-split-<ver>-1.x86_64.rpm`, `happ-ru-split-<ver>-1.aarch64.rpm` (Fedora/RHEL/openSUSE)
- `happ-ru-split-<ver>-1-x86_64.pkg.tar.zst`, `happ-ru-split-<ver>-1-aarch64.pkg.tar.zst` (Arch/Manjaro)
- `happ-ru-split-linux-amd64.tar.gz`, `happ-ru-split-linux-arm64.tar.gz` (архивы для однострочного установщика; архитектура определяется автоматически)
- `SHA256SUMS`

Сборка `amd64` и `arm64` идёт нативно на соответствующих GitHub-раннерах.

`install.sh` устанавливает:

- `/usr/bin/happ-ru-split` (CLI, демон и GUI в одном бинарнике)
- `/usr/share/happ-ru-split/ru_cidrs.txt` и `ru_cidrs6.txt`
- `/etc/systemd/system/happ-ru-split.service` (включён, захарднен)
- `/etc/systemd/system/happ-ru-split-update.{service,timer}` (еженедельное обновление списков)
- `/etc/happ-ru-split.conf` (необязательный конфиг, создаётся при отсутствии)
- `/usr/share/applications/happ-ru-split.desktop` + иконку (**Happ RU Split** в меню)
- `/usr/share/polkit-1/actions/ru.happ.happ-ru-split.policy`

Затем запусти **Happ RU Split** из меню (или `happ-ru-split gui`), переключи тумблер
и подключись в Happ как обычно. Старая установка в `/usr/local` мигрируется
автоматически.

### Проверка

```sh
happ-ru-split status
# Daemon running : yes
# Happ TUN       : happ-xray
# Split rules    : yes
# Uplink         : via 192.168.2.1 dev wlp2s0
# RU prefixes    : 8706

sudo happ-ru-split doctor   # полная диагностика

ip route get 5.255.255.242      # ya.ru -> via <физический шлюз> dev <физ.>, не happ-xray
ip route get 1.1.1.1            #       -> dev happ-xray (через туннель)
ip -6 route get 2a00:1450::1    # IPv6 RU -> via <физический IPv6 шлюз> (если есть IPv6 uplink)
ip route show proto 66 | wc -l  # 8706 (+ IPv6-маршруты, если доступны)
```

Есть `happ-ru-split status --json` для скриптов; код возврата `0`, когда маршруты
активны, и `3` иначе.

## Команды

```
happ-ru-split run [--list PATH] [--list6 PATH] [--state PATH] [--debug] [--poll 30s]
happ-ru-split status [--json]
happ-ru-split cleanup                     # удалить все маршруты proto 66
happ-ru-split update-cidrs [--list PATH] [--list6 PATH]  # обновить из ipverse/rir-ip
happ-ru-split gui                         # открыть графическое окно
happ-ru-split set-enabled on|off          # включить/выключить службу (root)
happ-ru-split doctor                      # проверить Happ, TUN, шлюз, списки, службу
happ-ru-split version
```

## Конфигурация

Systemd-юнит читает `/etc/happ-ru-split.conf` (необязательные строки `KEY=VALUE`):

```
# HAPP_RU_SPLIT_IFACE=happ-xray      # своё имя/префикс TUN-интерфейса Happ
# HAPP_RU_SPLIT_LIST=/usr/share/happ-ru-split/ru_cidrs.txt
# HAPP_RU_SPLIT_LIST6=/usr/share/happ-ru-split/ru_cidrs6.txt
# HAPP_RU_SPLIT_DEBUG=1             # подробный лог
```

Те же переменные окружения понимают CLI и GUI.

## Обновление списков подсетей

```sh
sudo happ-ru-split update-cidrs           # установленный бинарник, IPv4 + IPv6
make update-cidrs                         # обновить data/ru_cidrs{,6}.txt в репозитории
```

Кнопка в GUI и еженедельный `happ-ru-split-update.timer` делают то же самое
автоматически. Демон замечает изменение файлов и переприменяет маршруты.

## Удаление

```sh
sudo ./install.sh --uninstall
```

или удалите пакет штатным пакетным менеджером. Демон удаляет свои маршруты при
остановке (`SIGTERM`); после аварийного завершения или перезагрузки следующий запуск
приведёт состояние в порядок.

## Файлы

```
/usr/bin/happ-ru-split
/usr/share/happ-ru-split/ru_cidrs.txt
/usr/share/happ-ru-split/ru_cidrs6.txt
/etc/happ-ru-split.conf
/etc/systemd/system/happ-ru-split.service
/etc/systemd/system/happ-ru-split-update.service
/etc/systemd/system/happ-ru-split-update.timer
/run/happ-ru-split/state.json
```

## Ограничения

- **IPv6** обходится только при наличии физического IPv6 default-маршрута со шлюзом;
  on-link IPv6 default без шлюза пока не поддерживается. На Windows IPv6 ещё не
  реализован.
- Только **TUN-режим** Happ; в Proxy-режиме через Happ идут лишь прокси-осведомлённые
  приложения, и разделять на уровне ядра нечего.
- Если будущая версия Happ переименует TUN-интерфейс (всё, кроме `happ-xray*`,
  `happ-tun*`, `happ-wg*`), процесс ядра или путь установки (сейчас `/opt/happ/…`),
  понадобится небольшая правка — или задайте `HAPP_RU_SPLIT_IFACE`.
- Маршруты лежат в основной таблице с протоколом `66`; если сетевой менеджер сбросит
  все маршруты при переподключении, движок добавит их заново на следующем тике.
- Применение добавляет ~8.7k IPv4-маршрутов (и ~2.1k IPv6) одним вызовом `ip -batch`
  один раз при подключении Happ; поиск в ядре остаётся O(биты префикса).

## Структура репозитория

```
cmd/happ-ru-split/          CLI: run, status, cleanup, update-cidrs, gui, doctor
internal/cidrs/             разбор, проверка и склейка CIDR (IPv4 + IPv6)
internal/control/           статус, включение/выключение, обновление, doctor
internal/gui/               Gio GUI: монохромная тема, RU/EN, тест-снимок
internal/engine/            конечный автомат: когда применять/убирать правила
internal/daemon/            цикл событий, наблюдатели, сигналы
internal/state/             состояние в /run/state.json
internal/sys/               хелперы ОС (детект TUN Happ, шлюзы)
internal/backend/linux/     более конкретные маршруты proto 66 (IPv4 + IPv6)
internal/backend/windows/   IPv4-маршруты через netsh (базовый код, не тестирован); WFP в планах
packaging/systemd/          захардненные юниты и таймер
packaging/                  desktop-файл, иконка, polkit-политика, nfpm, скрипты
data/ru_cidrs.txt           встроенный список RU IPv4
data/ru_cidrs6.txt          встроенный список RU IPv6
tools/update-ru-cidrs.sh    обновление обоих встроенных списков
tools/build-packages.sh     сборка tarball, .deb, .rpm, .pkg.tar.zst
tests/netns.sh              интеграционный тест в network namespace
```

## Сборка и тестирование

GUI сделан на [Gio](https://gioui.org) (чистый Go; cgo только для привязок
X11/Wayland/EGL). Тег `novulkan` отключает необязательный Vulkan-бэкенд.

Зависимости сборки в Debian/Ubuntu:

```sh
sudo apt install gcc pkg-config libegl1-mesa-dev libwayland-dev \
  libxkbcommon-dev libxkbcommon-x11-dev libx11-dev libx11-xcb-dev \
  libxcursor-dev libxfixes-dev
```

В Arch/Manjaro аналогичные пакеты: `base-devel pkgconf libegl wayland
libxkbcommon libx11 libxcursor libxfixes`.

```sh
make build                 # бинарник Linux с GUI -> bin/happ-ru-split
make test                  # go test -tags novulkan ./...
golangci-lint run --build-tags novulkan ./...
shellcheck install.sh tools/*.sh tests/*.sh packaging/scripts/*.sh
sudo ./tests/netns.sh bin/happ-ru-split   # изолированный тест IPv4/IPv6-маршрутизации

# пакеты (нужны nfpm и zstd):
tools/build-packages.sh 0.3.0 amd64

GOOS=windows GOARCH=amd64 go build -tags novulkan -o bin/happ-ru-split.exe ./cmd/happ-ru-split
```

Отрисовать снимок окна без дисплея:

```sh
SNAPSHOT="$PWD/docs/screenshot.png" go test -tags novulkan ./internal/gui -run TestSnapshot
```

## Сторонние компоненты

- Шрифт интерфейса: **Manrope** (Mikhail Sharanda), лицензия SIL Open Font License
  1.1 — см. [`internal/gui/fonts/OFL.txt`](internal/gui/fonts/OFL.txt).

## Лицензия

MIT — см. [LICENSE](LICENSE).
