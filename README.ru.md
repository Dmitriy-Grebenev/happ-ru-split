# happ-ru-split

**Русские IPv4-подсети идут напрямую, минуя TUN-туннель [Happ](https://happ.info/) — всё
остальное идёт через туннель.** Российские сайты больше не ходят через зарубежный
прокси, и при этом в ядро (и в ядро Xray внутри Happ) не загружаются тысячи маршрутов.

[English version](README.md)

<p align="center">
  <img src="docs/screenshot.png" width="420" alt="Окно Happ RU Split">
</p>

## Как это работает

TUN-режим Happ (ядро Xray) ставит маршрут по умолчанию в интерфейс `happ-xray`,
поэтому каждый пакет уходит через прокси. Этот демон сохраняет такое поведение для
всего, **кроме** адресов из российских IPv4-диапазонов, добавляя более конкретные
маршруты для российских префиксов прямо через физический шлюз:

```
ip route replace <ru-префикс> via <физический шлюз> dev <физический интерфейс> proto 66
```

1. Демон ждёт появления TUN-интерфейса Happ (`happ-xray`, `happ-tun`, `happ-wg`),
   пока запущен процесс ядра Happ. Нет TUN — нет маршрутов, ядро не трогается.
2. Когда TUN появился, демон отдаёт все ~8.7k российских префиксов одному процессу
   `ip -batch` (метка `proto 66`, применение ~0.3 с). Каждый российский префикс
   конкретнее маршрутов Happ `0.0.0.0/1` + `128.0.0.0/1`, поэтому ядро выбирает
   физический маршрут уже при первом поиске — вместе с правильным адресом источника.
   Всё остальное идёт по маршрутам Happ в туннель.
3. Когда TUN пропал (Happ отключился / ядро остановилось), маршруты удаляются
   (`ip route flush proto 66`).
4. Изменения отслеживаются по дешёвому состоянию ОС (`/sys/class/net`,
   `/proc/net/route`, mtime файла со списком). Никакого периодического опроса ядра и
   nftables не нужно.

Всё **событийно**: наблюдатель раз в секунду применяет маршруты только когда TUN или
физический шлюз реально поменялись, плюс страховочный reconcile раз в 30 секунд,
который проверяет, что маршруты ещё на месте.

Это чисто IP-разделение (как `AllowedIPs` в AmneziaWG), а не по доменам: `.ru`-сайты
за зарубежным CDN идут через туннель, зарубежные сайты в России — напрямую. Профили
маршрутизации Happ продолжают работать, но добавлять тысячи CIDR в `directIp` больше
не нужно.

## Графический интерфейс и простой переключатель

Откройте **Happ RU Split** в меню приложений (или выполните `happ-ru-split gui`).
Окно показывает состояние в реальном времени (туннель Happ, физический шлюз,
число префиксов, состояние службы) и содержит один большой переключатель:

- **включено** — фоновая служба включена и работает; российские IPv4-адреса идут
  напрямую, всё остальное — через туннель Happ;
- **выключено** — служба отключена и остановлена, её маршруты удалены, весь
  трафик идёт через Happ.

Переключатель использует polkit (`pkexec`), поэтому обычный пользователь просто
подтверждает системный запрос пароля; терминал не нужен. Состояние сохраняется
после перезагрузки (systemd enable/disable). Если Happ ещё не подключён, окно
показывает «Ожидание Happ», и разделение включится само, как только появится
туннель.

`sudo ./install.sh` добавляет пункт меню **Happ RU Split**, градиентную иконку и
polkit-политику — больше ничего настраивать не нужно.

## Статус

| Платформа | Статус |
| --- | --- |
| Linux (iproute2, маршруты proto 66) | ✅ работает |
| Windows (маршруты; WFP пока нет) | ⚠️ базовый код, **на Windows не тестировался** (написан на Linux) |
| macOS / Android | пока не планируется |

Движок, работа со списком CIDR, CLI и демон — кроссплатформенные (Go); бэкенд
Linux живёт в `internal/backend/linux`, бэкенд Windows подключается через те же
интерфейсы.

## Windows (экспериментально, не тестировалось)

> **Внимание:** версия для Windows была написана на Linux, собрана кросс-компиляцией
> (`GOOS=windows`) и **ни разу не запускалась на настоящей Windows**. Проверить её в
> Windows-контейнере под Linux тоже невозможно (Windows-контейнерам нужно ядро
> Windows). Это базовый каркас, который нужно допилить и отладить на Windows.

Что уже есть в `internal/backend/windows` / `internal/sys/windows.go`:

- определение TUN-адаптера Happ по имени (`happ-*` / содержит `happ` + `tun`,
  `xray`, `wg`; можно переопределить через `HAPP_RU_SPLIT_IFACE=<имя адаптера>`);
- физический шлюз по умолчанию из `route.exe print -4`;
- пакет более конкретных маршрутов для RU-префиксов через физический шлюз,
  сгенерированный скриптом для `netsh -f` (`interface ipv4 add route prefix=...`) —
  тот же принцип longest-prefix-match, что и в Linux-бэкенде;
- список добавленных маршрутов хранится в
  `%ProgramData%\happ-ru-split\applied_routes.txt` и используется для `cleanup` /
  `status`;
- пути по умолчанию для списка и состояния — в `%ProgramData%\happ-ru-split\`.

Что осталось доделать на Windows:

- **WFP-разрешения не реализованы.** Xray TUN в Happ на Windows может включать
  leak protection (`autoSystemWfpBlockLeak`), который блокирует трафик в обход TUN.
  Если российские сайты остаются недоступны при включённом туннеле — добавьте
  WFP permit-фильтры для RU-префиксов (ориентир — WFP-часть в
  `amnezia-ru-split/windows`).
- Синтаксис/локаль `netsh` и реальные имена адаптеров Happ нужно проверить на живой
  системе (если `netsh` не примет скрипт, можно перейти на IP Helper API /
  PowerShell `New-NetRoute`).
- Пока нет службы Windows/установщика и планировщика обновления CIDR; запускать
  `happ-ru-split.exe run --list ...` из консоли администратора (или обернуть в
  службу позже).
- `HappTUN()` на Windows пока не проверяет запущенный процесс ядра Happ.
- Нужны тесты на Windows; существующие Go-тесты покрывают платформонезависимые
  части (движок, CIDR).

Кросс-сборка из Linux:

```sh
GOOS=windows GOARCH=amd64 go build -o bin/happ-ru-split.exe ./cmd/happ-ru-split
```

## Требования

- Linux с **systemd** и `ip` из iproute2 (nftables не нужен);
- для GUI: графическая сессия (X11 или Wayland) с обычными библиотеками
  EGL/Wayland/X11; для сборки из исходников также нужны dev-пакеты из раздела
  [Сборка](#сборка);
- десктопный [Happ](https://github.com/Happ-proxy/happ-desktop), включённый **TUN-режим**
  (по умолчанию в Happ; Proxy-режим не трогается);
- root (systemd-юнит работает от root).

## Установка

```sh
git clone https://github.com/Dmitriy-Grebenev/happ-ru-split.git
cd happ-ru-split
make build          # или: go build -o bin/happ-ru-split ./cmd/happ-ru-split
sudo ./install.sh
```

`install.sh` устанавливает:

- `/usr/local/bin/happ-ru-split` (CLI, демон и GUI в одном бинарнике)
- `/usr/local/share/happ-ru-split/ru_cidrs.txt`
- `/etc/systemd/system/happ-ru-split.service` (запускается при загрузке, включён)
- `/etc/systemd/system/happ-ru-split-update.{service,timer}` (еженедельное обновление списка)
- `/usr/share/applications/happ-ru-split.desktop` + иконку (пункт меню **Happ RU Split**)
- `/usr/share/polkit-1/actions/ru.happ.happ-ru-split.policy` (красивый запрос пароля для переключателя)

После этого запусти **Happ RU Split** из меню приложений (или `happ-ru-split gui`),
переключи большой тумблер и открой Happ, подключись как обычно. Через секунду после
поднятия туннеля `happ-ru-split status` покажет активные правила. **Никаких кнопок в
Happ нажимать не нужно**: его профиль маршрутизации и подписка не трогаются.

### Проверка

```sh
happ-ru-split status
# Daemon running : yes
# Happ TUN       : happ-xray
# Split rules    : yes
# Uplink         : via 192.168.2.1 dev wlp2s0
# RU prefixes    : 8706

ip route get 5.255.255.242      # ya.ru -> via <физический шлюз> dev <физ.>, не happ-xray
ip route get 1.1.1.1            #       -> dev happ-xray (через туннель)
ip route show proto 66 | wc -l  # 8706
```

Есть `happ-ru-split status --json` для скриптов; код возврата `0`, когда правила
активны, и `3` иначе.

## Команды

```
happ-ru-split run [--list PATH] [--state PATH] [--debug] [--poll 30s]
happ-ru-split status [--json]
happ-ru-split cleanup                     # удалить все маршруты proto 66
happ-ru-split update-cidrs [--list PATH]  # обновить список из ipverse/rir-ip
happ-ru-split gui                         # открыть графическое окно
happ-ru-split set-enabled on|off          # включить/выключить службу (root)
happ-ru-split version
```

После `update-cidrs` перезапускать демон не нужно: он замечает изменённый файл и
переприменяет маршруты.

## Обновление списка подсетей

```sh
sudo happ-ru-split update-cidrs            # установленный бинарник
# или:
make update-cidrs && sudo ./install.sh     # обновить data/ru_cidrs.txt в репозитории
```

Таймер `happ-ru-split-update.timer` делает то же самое еженедельно.

## Удаление

```sh
sudo ./install.sh --uninstall
```

Демон удаляет свои маршруты при остановке (`SIGTERM`). После аварийного завершения или
перезагрузки `happ-ru-split run` приведёт состояние в порядок при следующем запуске,
а `happ-ru-split cleanup` удалит всё вручную.

## Файлы

```
/usr/local/bin/happ-ru-split
/usr/local/share/happ-ru-split/ru_cidrs.txt
/etc/systemd/system/happ-ru-split.service
/etc/systemd/system/happ-ru-split-update.service
/etc/systemd/system/happ-ru-split-update.timer
/run/happ-ru-split/state.json
```

## Ограничения

- Пока только **IPv4** (список IPv4).
- Только **TUN-режим** Happ; в Proxy-режиме через Happ идут лишь прокси-осведомлённые
  приложения, и разделять на уровне ядра нечего.
- Если будущая версия Happ переименует TUN-интерфейс (всё, кроме `happ-xray*`,
  `happ-tun*`, `happ-wg*`), процесс ядра или путь установки (сейчас `/opt/happ/…`),
  понадобится небольшая правка в `internal/sys/sys.go`. Файлы Happ демон не трогает.
- Маршруты лежат в основной таблице с протоколом `66`; если сетевой менеджер сбросит
  все маршруты при переподключении, движок добавит их заново на следующем тике
  наблюдателя (или страховочном 30-секундном).
- Применение добавляет ~8.7k маршрутов одним вызовом `ip -batch` (около 0.3 с один
  раз при подключении Happ), а не на каждый пакет: поиск в ядре остаётся O(биты
  префикса).

## Структура репозитория

```
cmd/happ-ru-split/          CLI: run, status, cleanup, update-cidrs
internal/cidrs/             разбор, проверка и склейка CIDR
internal/engine/            конечный автомат: когда применять/убирать правила
internal/daemon/            цикл событий, наблюдатели, сигналы
internal/state/             состояние в /run/state.json
internal/sys/               хелперы ОС (детект TUN Happ, физический шлюз)
internal/backend/linux/     более конкретные маршруты proto 66 (Linux)
internal/control/           статус и включение/выключение (systemctl/pkexec)
internal/gui/               Gio GUI: тема, фон, окно, тест-снимок
internal/backend/windows/   маршруты через netsh (базовый код, не тестирован); WFP в планах
packaging/systemd/          юниты и таймер
data/ru_cidrs.txt           встроенный список RU IPv4
tools/update-ru-cidrs.sh    обновление встроенного списка
```

## Сборка

GUI сделан на [Gio](https://gioui.org) (чистый Go; cgo используется только для
привязок X11/Wayland/EGL). Тег `novulkan` отключает необязательный Vulkan-бэкенд,
поэтому заголовки Vulkan не нужны.

Зависимости сборки в Debian/Ubuntu:

```sh
sudo apt install gcc pkg-config libegl1-mesa-dev libwayland-dev \
  libxkbcommon-dev libxkbcommon-x11-dev libx11-dev libx11-xcb-dev \
  libxcursor-dev libxfixes-dev
```

В Arch/Manjaro аналогичные пакеты: `base-devel pkgconf libegl wayland
libxkbcommon libx11 libxcursor libxfixes` (обычно уже стоят в десктопной системе).

```sh
make build                 # бинарник Linux с GUI -> bin/happ-ru-split
make test                  # go test -tags novulkan ./...
GOOS=windows GOARCH=amd64 go build -tags novulkan -o bin/happ-ru-split.exe ./cmd/happ-ru-split  # Windows
```

Отрисовать снимок окна без дисплея (пригодится в CI/разработке):

```sh
SNAPSHOT=docs/screenshot.png go test -tags novulkan ./internal/gui -run TestSnapshot
```

## Лицензия

MIT — см. [LICENSE](LICENSE).
