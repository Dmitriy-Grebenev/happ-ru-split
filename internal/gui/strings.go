package gui

import (
	"os"
	"strings"
)

// tr holds the localized GUI strings.
type tr struct {
	Subtitle string

	PillBusy    string
	PillActive  string
	PillWaiting string
	PillOff     string

	HeroTitleOn   string
	HeroTitleWait string
	HeroTitleOff  string

	HeroSubBusy string
	HeroSubOn   string
	HeroSubWait string
	HeroSubOff  string

	Eyebrow     string
	ToggleLabel string
	ToggleOn    string // hint when currently enabled
	ToggleOff   string // hint when currently disabled
	ToggleBusy  string

	RowTun      string
	RowGateway  string
	RowPrefixes string
	RowService  string

	TunNotConnected string
	ServiceRunning  string
	ServiceStopped  string

	UpdatedAt   string // format with %s
	UpdateBtn   string
	Updating    string
	UpdatedDone string

	Footer       string
	AuthCanceled string

	NotifyOnBody  string
	NotifyOffBody string
}

var translations = map[string]tr{
	"ru": {
		Subtitle: "Happ · прямые российские IP",

		PillBusy:    "ПРИМЕНЯЕТСЯ",
		PillActive:  "АКТИВНО",
		PillWaiting: "ОЖИДАНИЕ HAPP",
		PillOff:     "ВЫКЛЮЧЕНО",

		HeroTitleOn:   "Разделение включено",
		HeroTitleWait: "Ожидание Happ",
		HeroTitleOff:  "Разделение выключено",

		HeroSubBusy: "Подтвердите действие в системном окне…",
		HeroSubOn:   "Российские IPv4- и IPv6-адреса идут напрямую, минуя туннель. Остальной трафик — через Happ.",
		HeroSubWait: "Всё готово. Подключитесь к серверу в Happ — разделение включится автоматически.",
		HeroSubOff:  "Весь трафик идёт через Happ. Включите переключатель, чтобы российские адреса шли напрямую.",

		Eyebrow:     "УПРАВЛЕНИЕ",
		ToggleLabel: "Разделение трафика",
		ToggleOn:    "Нажмите, чтобы выключить",
		ToggleOff:   "Нажмите, чтобы включить",
		ToggleBusy:  "Применяется…",

		RowTun:      "Туннель Happ",
		RowGateway:  "Физический шлюз",
		RowPrefixes: "Российские префиксы",
		RowService:  "Служба",

		TunNotConnected: "Не подключён",
		ServiceRunning:  "работает",
		ServiceStopped:  "остановлена",

		UpdatedAt:   "Список от %s",
		UpdateBtn:   "Обновить",
		Updating:    "Обновление…",
		UpdatedDone: "Список префиксов обновлён",

		Footer:       "Работает в TUN-режиме Happ",
		AuthCanceled: "Авторизация отменена",

		NotifyOnBody:  "Российские адреса идут напрямую, остальное — через Happ",
		NotifyOffBody: "Разделение выключено, весь трафик идёт через Happ",
	},
	"en": {
		Subtitle: "Happ · Russian IPs go direct",

		PillBusy:    "APPLYING",
		PillActive:  "ACTIVE",
		PillWaiting: "WAITING FOR HAPP",
		PillOff:     "DISABLED",

		HeroTitleOn:   "Split is enabled",
		HeroTitleWait: "Waiting for Happ",
		HeroTitleOff:  "Split is disabled",

		HeroSubBusy: "Confirm the action in the system dialog…",
		HeroSubOn:   "Russian IPv4 and IPv6 addresses go directly, bypassing the tunnel. Everything else goes through Happ.",
		HeroSubWait: "All set. Connect to a server in Happ and the split will start automatically.",
		HeroSubOff:  "All traffic goes through Happ. Flip the switch to route Russian addresses directly.",

		Eyebrow:     "CONTROL",
		ToggleLabel: "Split tunneling",
		ToggleOn:    "Click to disable",
		ToggleOff:   "Click to enable",
		ToggleBusy:  "Applying…",

		RowTun:      "Happ tunnel",
		RowGateway:  "Physical gateway",
		RowPrefixes: "Russian prefixes",
		RowService:  "Service",

		TunNotConnected: "Not connected",
		ServiceRunning:  "running",
		ServiceStopped:  "stopped",

		UpdatedAt:   "List from %s",
		UpdateBtn:   "Update",
		Updating:    "Updating…",
		UpdatedDone: "Prefix list updated",

		Footer:       "Works in Happ TUN mode",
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
