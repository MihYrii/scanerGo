# AGENTS.md — EANScannerEmu Serial

**Платформа:** Linux Mint · **Стек:** Go + Fyne · **Версия ТЗ:** упрощена пользователем (один экран).

> Обязательные инструкции для агентов. Это упрощённая версия проекта: PTY-транспорт
> сохранён, но интерфейс сведён к одному окну без профилей/импорта/редактора.

## 1. Задача

Приложение создаёт виртуальный последовательный порт (PTY) и передаёт туда
готовые коды EAN-8/EAN-13 и Data Matrix (включая GS1 DataMatrix) побайтово.

- Целевая программа сканирует `/dev` по маске `/dev/ttyUSB*` и выбирает
  `/dev/ttyUSB99`.
- Статическую `/dev/ttyUSB99` создаёт пользователь/скрипт от root один раз.
- `scanerGo` держит PTY **master** и пишет в него; **никогда не открывает
  slave на запись**.
- Пользовательскую ссылку `/run/user/<UID>/eanscanner/ttyUSB99` обновляет
  приложение при запуске на актуальный `/dev/pts/N`.

## 2. Стек

- Go 1.22+, `CGO_ENABLED=1`.
- Fyne `fyne.io/fyne/v2 v2.8.3`.
- PTY: `github.com/creack/pty v1.1.24`.
- Syscalls: `golang.org/x/sys v0.30.0`.
- Stdlib: `encoding/json`, `log/slog`, `os`, `context`.

Зависимости фиксируются в `go.mod`; `go.sum` создаётся `go mod tidy` на Linux.

## 3. Структура

```text
cmd/eanscanner/main.go
internal/app/app.go        — оркестрация, очередь, отправка, проверка порта
internal/gui/gui.go        — одно окно
internal/serial/           — PTY, termios, flock, ссылки, RX/TX
internal/protocol/         — Classify, Build, ConvertGS, HEX/ASCII, WriteAll
internal/storage/          — config.json, queue.json, атомарная запись
internal/logger/           — slog + ротация 10 МиБ × 5
tests/integration/         — PTY + независимый клиент (тег linux && integration)
tests/system/              — нагрузка (тег linux && load)
```

GUI не импортирует `serial`; использует алиасы из `app`. `protocol` — чистые
функции. `serial` принимает/отдаёт `[]byte`.

## 4. Порт и передача

- `serial.Config`: `LinkName` (`ttyScanner`) и `PortName` (`ttyUSB99`).
- `serial.Open` создаёт PTY, raw termios 8N1, публикует обе ссылки на slave,
  берёт `flock`.
- Отключение клиента (EIO) не роняет приложение; чтение продолжается с
  backoff. Единственный writer-goroutine владеет TX.
- Частичная запись — ошибка, не успех; повтор с начала запрещён.

Конвейер отправки одной строки:

```text
строка -> убрать \r -> (ConvertGS?) [GS]/<GS>/\x1D -> 0x1D
       -> Classify(EAN|DataMatrix|GS1DataMatrix)
       -> Build: ]d2 (если GS1 и AIM) + payload + terminator
       -> serial.Send -> master -> slave -> целевая программа
```

- GS — всегда байт `0x1D`; в UI показывается `<GS>`.
- Преобразование `[GS]`/`<GS>`/`\x1D` — только при явной настройке `ConvertGS`.
- `]d2` добавляется только для GS1 DataMatrix и без дублирования.

## 5. UI и поведение

Одно окно:

- Порт: выпадающий список `/dev/ttyUSB*`, проверка ссылки, slave-путь.
- Очередь: многострочное поле, одна строка = один код.
- «Считать» — сохранить очередь (без отправки).
- «Очистить очередь».
- «Сканировать один» — последняя строка + задержка.
- «Сканировать все» — строки 1 → 2 → 3, задержка один раз перед пакетом.
- «Стоп».
- Настройки: terminator, AIM, ConvertGS, две задержки.

Задержки — секунды (0–3600), отдельные для одиночного и пакета.

## 6. Хранение

```text
~/.config/eanscanner-serial/config.json
~/.config/eanscanner-serial/queue.json
~/.config/eanscanner-serial/logs/
```

Очередь хранится как строка (Go string сохраняет `0x1D`; JSON экранирует).
Атомарная запись: temp + fsync + rename + fsync dir. Повреждённый файл
сохраняется как `*.corrupt-<UTC>` и не удаляется.

## 7. Команды

```bash
make build
make run
make test-pure          # protocol / storage / logger
make test
make test-integration
make test-load
gofmt -l .              # пусто
go vet ./...
```

Integration/load-тесты требуют Linux. Не заявлять об успехе без фактического
запуска команды.

## 8. Решения пользователя

- Существующий `/dev/ttyUSB*` не занимается; PTY остаётся транспортом.
- `/dev/ttyUSB99` создаётся внешним скриптом от root один раз.
- Очередь: по одному, «Считать» = сохранение/загрузка без отправки.
- «Все» — 1 → 2 → 3; «один» — всегда последний.
- Задержка для «всех» — один раз перед пакетом.
- GS1 — реальный байт `0x1D`.
- Профили, CSV, редактор AI, четыре вкладки, импорт/экспорт — удалены.
