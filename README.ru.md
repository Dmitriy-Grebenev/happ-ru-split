# happ-ru-split

**Русские IPv4-подсети идут напрямую, минуя TUN-туннель [Happ](https://happ.info/) — всё
остальное идёт через туннель.** Российские сайты больше не ходят через зарубежный
прокси, и при этом в ядро (и в ядро Xray внутри Happ) не загружаются тысячи маршрутов.

[English version](README.md)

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

## Статус

| Платформа | Статус |
| --- | --- |
| Linux (iproute2, маршруты proto 66) | ✅ работает |
| Windows (WFP + маршруты) | 🚧 заглушка, см. `internal/backend/windows` |
| macOS / Android | пока не планируется |

Движок, работа со списком CIDR, CLI и демон — кроссплатформенные (Go); бэкенд
Linux живёт в `internal/backend/linux`, бэкенд Windows подключается через те же
интерфейсы.

## Требования

- Linux с **systemd** и `ip` из iproute2 (nftables не нужен);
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

- `/usr/local/bin/happ-ru-split`
- `/usr/local/share/happ-ru-split/ru_cidrs.txt`
- `/etc/systemd/system/happ-ru-split.service` (запускается при загрузке, включён)
- `/etc/systemd/system/happ-ru-split-update.{service,timer}` (еженедельное обновление списка)

После этого просто открой Happ и подключись как обычно. Через секунду после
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
internal/backend/windows/   WFP + маршруты (заглушка, следующий этап)
packaging/systemd/          юниты и таймер
data/ru_cidrs.txt           встроенный список RU IPv4
tools/update-ru-cidrs.sh    обновление встроенного списка
```

## Сборка

```sh
go vet ./... && go test ./...
go build -o bin/happ-ru-split ./cmd/happ-ru-split          # Linux
GOOS=windows go build ./cmd/happ-ru-split                  # Windows (CLI; бэкенд-заглушка)
```

## Лицензия

MIT — см. [LICENSE](LICENSE).
