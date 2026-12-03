package i18n

import (
	"sort"
	"strings"
)

type Lang string

const (
	RU Lang = "ru"
	EN Lang = "en"
)

func Parse(s string) Lang {
	switch Lang(strings.ToLower(strings.TrimSpace(s))) {
	case EN:
		return EN
	default:
		return RU
	}
}

func (l Lang) String() string { return string(l) }

var catalogs = map[Lang]map[string]string{
	RU: {
		"app.title":            "EANScannerEmu Serial",
		"tab.scanner":          "Сканер",
		"tab.settings":         "Настройки",
		"tab.monitor":          "Монитор порта",
		"tab.profiles":         "Профили",
		"port.status":          "Состояние порта",
		"port.running":         "PTY активен",
		"port.path":            "Путь устройства",
		"port.waiting":         "Ожидание клиента",
		"port.connected":       "Клиент активен",
		"port.disconnected":    "Клиент отключён",
		"barcode.list":         "Штрихкоды",
		"barcode.add":          "Добавить",
		"barcode.edit":         "Изменить",
		"barcode.delete":       "Удалить",
		"barcode.copy":         "Копировать",
		"barcode.send":         "Отправить",
		"barcode.send_all":     "Отправить все",
		"barcode.import":       "Импорт",
		"barcode.export":       "Экспорт",
		"barcode.clear":        "Очистить список",
		"barcode.name":         "Название",
		"barcode.type":         "Тип",
		"barcode.payload":      "Payload",
		"barcode.description":  "Описание",
		"barcode.save":         "Сохранить",
		"barcode.cancel":       "Отмена",
		"barcode.selected":     "Выбрано",
		"barcode.none":         "Ничего не выбрано",
		"settings.serial":      "Параметры порта",
		"settings.baud":        "Baud Rate",
		"settings.databits":    "Data Bits",
		"settings.parity":      "Parity",
		"settings.stopbits":    "Stop Bits",
		"settings.flow":        "Flow Control",
		"settings.protocol":    "Протокол передачи",
		"settings.prefix":      "Prefix",
		"settings.suffix":      "Suffix",
		"settings.input":       "Ввод",
		"settings.text":        "Text",
		"settings.hex":         "HEX",
		"settings.terminator":  "Terminator",
		"settings.aim":         "AIM Identifier (]d2)",
		"settings.delay":       "Inter-scan delay, мс",
		"settings.validation":  "Валидация",
		"settings.strict":      "Strict",
		"settings.free":        "Free",
		"settings.ean_check":   "Проверять контрольную цифру EAN",
		"settings.language":    "Язык",
		"settings.save":        "Применить",
		"settings.saved":       "Настройки сохранены",
		"settings.pty_note":    "PTY не воспроизводит физические параметры UART; фактический режим всегда 8N1 raw.",
		"monitor.title":        "Журнал TX/RX",
		"monitor.clear":        "Очистить журнал",
		"monitor.ascii":        "ASCII",
		"monitor.hex":          "HEX",
		"monitor.empty":        "Журнал пуст",
		"monitor.tx":           "TX",
		"monitor.rx":           "RX",
		"monitor.error":        "Ошибка",
		"profiles.title":       "Профили",
		"profiles.import":      "Импорт профиля",
		"profiles.export":      "Экспорт профиля",
		"profiles.kind":        "Тип",
		"profiles.scanner":     "Сканер",
		"profiles.gs1":         "GS1",
		"profiles.version":     "Версия",
		"profiles.source":      "Источник",
		"profiles.builtin":     "Встроенный",
		"profiles.empty":       "Профилей нет",
		"profiles.use_gs1":     "Использовать для GS1",
		"profiles.use_scanner": "Использовать для сканера",
		"profiles.selected":    "Выбран профиль",
		"editor.title":         "Редактор Data Matrix",
		"editor.raw":           "Готовый payload",
		"editor.structured":    "Структурированный ввод",
		"editor.gtin":          "GTIN (AI 01)",
		"editor.serial":        "Serial Number (AI 21)",
		"editor.ai91":          "AI 91",
		"editor.ai92":          "AI 92",
		"editor.additional":    "Дополнительные AI (по одному в строке: AI=значение)",
		"editor.preview":       "Итоговая последовательность",
		"editor.length":        "Длина payload",
		"editor.valid":         "Валидация пройдена",
		"editor.invalid":       "Есть ошибки валидации",
		"editor.build":         "Собрать payload",
		"editor.insert_gs":     "Вставить GS",
		"editor.convert_esc":   "Преобразовать \\x1D и <GS>",
		"editor.wire":          "Wire (с Prefix/AIM/Suffix/Terminator)",
		"batch.progress":       "Пакетная отправка",
		"batch.pause":          "Пауза",
		"batch.resume":         "Продолжить",
		"batch.stop":           "Остановить",
		"batch.done":           "Пакет завершён",
		"batch.stopped":        "Пакет остановлен",
		"batch.failed":         "Ошибок",
		"import.result":        "Результат импорта",
		"import.added":         "Добавлено",
		"import.skipped":       "Пропущено дубликатов",
		"import.errors":        "Ошибок",
		"import.select_file":   "Выбрать файл",
		"import.type":          "Тип импортируемых кодов",
		"import.payload_col":   "Столбец Payload",
		"import.name_col":      "Столбец Name",
		"import.trim":          "Обрезать пробелы",
		"import.decode_gs":     "Преобразовать \\x1D и <GS>",
		"import.txt":           "Импорт TXT",
		"import.csv":           "Импорт CSV",
		"import.done":          "Импорт завершён",
		"status.ok":            "OK",
		"status.partial":       "Частично",
		"status.failed":        "Ошибка",
		"status.no_client":     "Нет клиента",
		"common.close":         "Закрыть",
		"common.error":         "Ошибка",
		"common.info":          "Информация",
		"common.confirm":       "Подтвердить",
		"common.yes":           "Да",
		"common.no":            "Нет",
		"lang.ru":              "Русский",
		"lang.en":              "English",
		"error.utf8":           "Данные не являются корректным UTF-8; используйте HEX",
		"error.ai_format":      "Дополнительный AI должен быть в формате AI=значение",
		"error.ai_empty":       "Пустое значение AI",
		"error.not_gs1":        "Профиль не является GS1-профилем",
		"error.not_scanner":    "Профиль не является профилем сканера",
		"send.written":         "Передано в PTY",
	},
	EN: {
		"app.title":            "EANScannerEmu Serial",
		"tab.scanner":          "Scanner",
		"tab.settings":         "Settings",
		"tab.monitor":          "Serial Monitor",
		"tab.profiles":         "Profiles",
		"port.status":          "Port status",
		"port.running":         "PTY active",
		"port.path":            "Device path",
		"port.waiting":         "Waiting for client",
		"port.connected":       "Client active",
		"port.disconnected":    "Client disconnected",
		"barcode.list":         "Barcodes",
		"barcode.add":          "Add",
		"barcode.edit":         "Edit",
		"barcode.delete":       "Delete",
		"barcode.copy":         "Copy",
		"barcode.send":         "Send",
		"barcode.send_all":     "Send all",
		"barcode.import":       "Import",
		"barcode.export":       "Export",
		"barcode.clear":        "Clear list",
		"barcode.name":         "Name",
		"barcode.type":         "Type",
		"barcode.payload":      "Payload",
		"barcode.description":  "Description",
		"barcode.save":         "Save",
		"barcode.cancel":       "Cancel",
		"barcode.selected":     "Selected",
		"barcode.none":         "Nothing selected",
		"settings.serial":      "Serial parameters",
		"settings.baud":        "Baud Rate",
		"settings.databits":    "Data Bits",
		"settings.parity":      "Parity",
		"settings.stopbits":    "Stop Bits",
		"settings.flow":        "Flow Control",
		"settings.protocol":    "Transmission protocol",
		"settings.prefix":      "Prefix",
		"settings.suffix":      "Suffix",
		"settings.input":       "Input",
		"settings.text":        "Text",
		"settings.hex":         "HEX",
		"settings.terminator":  "Terminator",
		"settings.aim":         "AIM Identifier (]d2)",
		"settings.delay":       "Inter-scan delay, ms",
		"settings.validation":  "Validation",
		"settings.strict":      "Strict",
		"settings.free":        "Free",
		"settings.ean_check":   "Validate EAN check digit",
		"settings.language":    "Language",
		"settings.save":        "Apply",
		"settings.saved":       "Settings saved",
		"settings.pty_note":    "PTY does not reproduce physical UART parameters; the actual mode is always 8N1 raw.",
		"monitor.title":        "TX/RX log",
		"monitor.clear":        "Clear log",
		"monitor.ascii":        "ASCII",
		"monitor.hex":          "HEX",
		"monitor.empty":        "Log is empty",
		"monitor.tx":           "TX",
		"monitor.rx":           "RX",
		"monitor.error":        "Error",
		"profiles.title":       "Profiles",
		"profiles.import":      "Import profile",
		"profiles.export":      "Export profile",
		"profiles.kind":        "Kind",
		"profiles.scanner":     "Scanner",
		"profiles.gs1":         "GS1",
		"profiles.version":     "Version",
		"profiles.source":      "Source",
		"profiles.builtin":     "Built-in",
		"profiles.empty":       "No profiles",
		"profiles.use_gs1":     "Use for GS1",
		"profiles.use_scanner": "Use for scanner",
		"profiles.selected":    "Selected profile",
		"editor.title":         "Data Matrix editor",
		"editor.raw":           "Raw payload",
		"editor.structured":    "Structured input",
		"editor.gtin":          "GTIN (AI 01)",
		"editor.serial":        "Serial Number (AI 21)",
		"editor.ai91":          "AI 91",
		"editor.ai92":          "AI 92",
		"editor.additional":    "Additional AIs (one per line: AI=value)",
		"editor.preview":       "Resulting sequence",
		"editor.length":        "Payload length",
		"editor.valid":         "Validation passed",
		"editor.invalid":       "Validation errors",
		"editor.build":         "Build payload",
		"editor.insert_gs":     "Insert GS",
		"editor.convert_esc":   "Convert \\x1D and <GS>",
		"editor.wire":          "Wire (Prefix/AIM/Suffix/Terminator included)",
		"batch.progress":       "Batch send",
		"batch.pause":          "Pause",
		"batch.resume":         "Resume",
		"batch.stop":           "Stop",
		"batch.done":           "Batch finished",
		"batch.stopped":        "Batch stopped",
		"batch.failed":         "Errors",
		"import.result":        "Import result",
		"import.added":         "Added",
		"import.skipped":       "Duplicate rows skipped",
		"import.errors":        "Errors",
		"import.select_file":   "Choose file",
		"import.type":          "Type of imported codes",
		"import.payload_col":   "Payload column",
		"import.name_col":      "Name column",
		"import.trim":          "Trim whitespace",
		"import.decode_gs":     "Convert \\x1D and <GS>",
		"import.txt":           "Import TXT",
		"import.csv":           "Import CSV",
		"import.done":          "Import finished",
		"status.ok":            "OK",
		"status.partial":       "Partial",
		"status.failed":        "Failed",
		"status.no_client":     "No client",
		"common.close":         "Close",
		"common.error":         "Error",
		"common.info":          "Information",
		"common.confirm":       "Confirm",
		"common.yes":           "Yes",
		"common.no":            "No",
		"lang.ru":              "Русский",
		"lang.en":              "English",
		"error.utf8":           "Data is not valid UTF-8; use HEX",
		"error.ai_format":      "Additional AI must use the AI=value format",
		"error.ai_empty":       "Empty AI value",
		"error.not_gs1":        "Profile is not a GS1 profile",
		"error.not_scanner":    "Profile is not a scanner profile",
		"send.written":         "Written to PTY",
	},
}

func T(lang Lang, key string) string {
	if c, ok := catalogs[lang]; ok {
		if v, ok := c[key]; ok {
			return v
		}
	}
	if v, ok := catalogs[EN][key]; ok {
		return v
	}
	return key
}

func Keys() []string {
	seen := make(map[string]struct{})
	for _, c := range catalogs {
		for k := range c {
			seen[k] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func Missing(lang Lang) []string {
	var out []string
	for _, k := range Keys() {
		if _, ok := catalogs[lang][k]; !ok {
			out = append(out, k)
		}
	}
	return out
}
