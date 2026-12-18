package gui

import (
	"os"
	"strings"
)

// tr holds the localized GUI strings.
type tr struct {
	StatusBusy    string
	StatusActive  string
	StatusWaiting string
	StatusOff     string

	HeroEyebrow   string
	HeroTitleOn   string
	HeroTitleWait string
	HeroTitleOff  string

	HeroSubBusy string
	HeroSubOn   string
	HeroSubWait string
	HeroSubOff  string

	ControlLabel string
	ControlOn    string
	ControlOff   string
	ControlBusy  string

	MetaEyebrow   string
	RowTun        string
	RowGateway    string
	RowGateway6   string
	RowPrefixes   string
	RowService    string
	RowList       string
	ValueNotConn  string
	ValueNoIPv6   string
	ValueNone     string
	ValueRunning  string
	ValueStopped  string
	UpdateBtn     string
	Updating      string
	UpdatedDone   string
	Footer        string
	AuthCanceled  string
	NotifyOnBody  string
	NotifyOffBody string
}

var translations = map[string]tr{
	"ru": {
		StatusBusy:    "ПРИМЕНЯЕТСЯ",
		StatusActive:  "АКТИВНО",
		StatusWaiting: "ОЖИДАНИЕ",
		StatusOff:     "ВЫКЛЮЧЕНО",

		HeroEyebrow:   "СОСТОЯНИЕ",
		HeroTitleOn:   "Включено",
		HeroTitleWait: "Ожидание Happ",
		HeroTitleOff:  "Выключено",

		HeroSubBusy: "Подтвердите действие в системном окне…",
		HeroSubOn:   "Российские IPv4- и IPv6-адреса идут напрямую, минуя туннель. Всё остальное — через Happ.",
		HeroSubWait: "Всё готово. Подключитесь к серверу в Happ — разделение включится само.",
		HeroSubOff:  "Весь трафик идёт через Happ. Включите разделение, чтобы российские адреса шли напрямую.",

		ControlLabel: "Разделение трафика",
		ControlOn:    "Нажмите, чтобы выключить",
		ControlOff:   "Нажмите, чтобы включить",
		ControlBusy:  "Применяется…",

		MetaEyebrow: "ПОДКЛЮЧЕНИЕ",
		RowTun:      "Туннель Happ",
		RowGateway:  "Шлюз",
		RowGateway6: "IPv6-шлюз",
		RowPrefixes: "Префиксы",
		RowService:  "Служба",
		RowList:     "Список",

		ValueNotConn: "не подключён",
		ValueNoIPv6:  "нет",
		ValueNone:    "—",
		ValueRunning: "работает",
		ValueStopped: "остановлена",

		UpdateBtn:    "ОБНОВИТЬ",
		Updating:     "ОБНОВЛЕНИЕ…",
		UpdatedDone:  "Список префиксов обновлён",
		Footer:       "TUN-РЕЖИМ HAPP",
		AuthCanceled: "Авторизация отменена",

		NotifyOnBody:  "Российские адреса идут напрямую, остальное — через Happ",
		NotifyOffBody: "Разделение выключено, весь трафик идёт через Happ",
	},
	"en": {
		StatusBusy:    "APPLYING",
		StatusActive:  "ACTIVE",
		StatusWaiting: "WAITING",
		StatusOff:     "DISABLED",

		HeroEyebrow:   "STATUS",
		HeroTitleOn:   "Enabled",
		HeroTitleWait: "Waiting for Happ",
		HeroTitleOff:  "Disabled",

		HeroSubBusy: "Confirm the action in the system dialog…",
		HeroSubOn:   "Russian IPv4 and IPv6 addresses go directly, bypassing the tunnel. Everything else goes through Happ.",
		HeroSubWait: "All set. Connect to a server in Happ and the split will start automatically.",
		HeroSubOff:  "All traffic goes through Happ. Enable the split to route Russian addresses directly.",

		ControlLabel: "Split tunneling",
		ControlOn:    "Click to disable",
		ControlOff:   "Click to enable",
		ControlBusy:  "Applying…",

		MetaEyebrow: "CONNECTION",
		RowTun:      "Happ tunnel",
		RowGateway:  "Gateway",
		RowGateway6: "IPv6 gateway",
		RowPrefixes: "Prefixes",
		RowService:  "Service",
		RowList:     "List",

		ValueNotConn: "not connected",
		ValueNoIPv6:  "none",
		ValueNone:    "—",
		ValueRunning: "running",
		ValueStopped: "stopped",

		UpdateBtn:    "UPDATE",
		Updating:     "UPDATING…",
		UpdatedDone:  "Prefix list updated",
		Footer:       "HAPP TUN MODE",
		AuthCanceled: "Authentication cancelled",

		NotifyOnBody:  "Russian addresses go directly, everything else through Happ",
		NotifyOffBody: "Split disabled, all traffic goes through Happ",
	},
}

func detectLang() string {
	if v := strings.ToLower(os.Getenv("HAPP_RU_SPLIT_GUI_LANG")); strings.HasPrefix(v, "en") {
		return "en"
	} else if strings.HasPrefix(v, "ru") {
		return "ru"
	}
	for _, key := range []string{"LC_ALL", "LC_MESSAGES", "LANG"} {
		if v := strings.ToLower(os.Getenv(key)); v != "" {
			if strings.HasPrefix(v, "ru") {
				return "ru"
			}
			if strings.HasPrefix(v, "en") {
				return "en"
			}
		}
	}
	return "en"
}
