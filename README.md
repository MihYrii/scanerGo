# EANScannerEmu Serial

Эмулятор сканера штрихкодов для Linux Mint: приложение создаёт Linux PTY и
публикует стабильный путь `/run/user/<UID>/eanscanner/ttyScanner`, через который
любое приложение может читать и писать как через последовательный порт.

Реализация следует ТЗ v1.1: Go + Fyne, без Docker, без БД и без сетевых сервисов.

## Возможности

- EAN-8, EAN-13 (проверка контрольной цифры отключаема).
- Data Matrix (произвольные байты).
- GS1 DataMatrix: AI-парсер, `]d2`, GS `0x1D`, Strict/Free-валидация.
- Prefix → AIM → Payload → Suffix → Terminator.
- Ввод бинарных байтов в режимах Text и HEX.
- Ручной и пакетный TX, пауза/продолжение/остановка, прогресс.
- RX-монитор в ASCII и HEX.
- Импорт TXT/CSV, экспорт JSON + Base64.
- JSON-хранилище, атомарная запись, восстановление после повреждения файлов,
  ротация логов 10 МиБ × 5.
- Русский и английский интерфейс.
- Защита от второго экземпляра через `flock`.

Профили товарных групп «Честного ЗНАКа» намеренно не реализуются. Коды ЧЗ
передаются как GS1 DataMatrix с общими правилами GS1 и выбранным GS1-профилем.
Профили сканеров и GS1-профили доступны во вкладке Profiles.

## Сборка и запуск (Linux Mint)

Зависимости:

```bash
sudo apt install gcc libgl1-mesa-dev xorg-dev
# Wayland (опционально): sudo apt install libwayland-dev libxkbcommon-dev
```

Требуется Go 1.22+ и `CGO_ENABLED=1`.

```bash
go build -trimpath -o bin/eanscanner ./cmd/eanscanner
./bin/eanscanner
# или
make build
make run
```

При первой сборке на Linux нужно получить зависимости и сформировать `go.sum`
(в текущей поставке `go.sum` отсутствует, потому что зависимости не скачивались):

```bash
go mod download
go mod tidy
```

Запуск выполняется от обычного пользователя, root не нужен.

## Использование PTY

После запуска:

```bash
ls -l /run/user/$(id -u)/eanscanner/ttyScanner
# ttyScanner -> /dev/pts/N
```

Пример независимого клиента:

```bash
stty -F /run/user/$(id -u)/eanscanner/ttyScanner raw -echo 9600
cat /run/user/$(id -u)/eanscanner/ttyScanner | xxd
```

Важно: PTY — программный последовательный интерфейс, а не физический UART.
Baud/Data Bits/Parity/Stop Bits/Flow Control сохраняются и отображаются, но
не воспроизводятся электрически. Termios всегда принудительно переводится в
raw 8N1, чтобы не искажать байты; программный flow control (XON/XOFF) не
включается. Фактическая скорость UART не эмулируется.

## Конфигурация

```text
~/.config/eanscanner-serial/config.json
~/.config/eanscanner-serial/barcodes.json
~/.config/eanscanner-serial/profiles/
~/.config/eanscanner-serial/logs/
```

Payload в JSON хранится в Base64 (стандартное кодирование `[]byte`).
Повреждённый JSON не удаляется: он сохраняется как `*.corrupt-<UTC>`, затем
создаются настройки по умолчанию.

## Передача

Порядок байтов: Prefix → AIM (только GS1 DataMatrix, `]d2`) → Payload → Suffix →
Terminator. AIM не добавляется к обычному Data Matrix и не дублируется, если
Prefix заканчивается на `]d2` или Payload начинается с `]d2`. GS всегда
передаётся как один байт `0x1D`; в интерфейсе отображается `<GS>`.

Единый writer-goroutine владеет очередью TX. `WriteAll` обрабатывает частичные
записи; частичная запись/таймаут — это ошибка, а не успех. Успешная запись в
PTY означает только приём байтов ядром, но не обработку целевым приложением.

## Импорт и экспорт

- TXT: одна запись на строку, UTF-8 BOM только в начале, внутренние байты
  сохраняются; trim/escape — явные опции.
- CSV: выбор столбцов Payload/Name, тип на импорт, ошибки по строкам,
  дубликаты по `(Type, Payload)` пропускаются с отчётом.
- Экспорт: JSON + Base64; CSV-экспорт не поддерживается, чтобы не терять
  произвольные байты.

## Тесты

```bash
make test-pure          # без Fyne/PTY, работает и на Windows
make test               # на Linux, с Fyne
make test-race
make test-integration   # реальный PTY + независимый клиент, тег integration
make test-load          # 1k/10k отправок, длинные payload, тег load
```

Integration-тесты требуют Linux и не требуют root. 8-часовой soak —
отдельный ручной/ночной прогон.

## Ограничения

- Приложение поддерживает только Linux (PTY/termios).
- Один экземпляр на пользователя: второй запуск завершается сообщением.
- Нет команд сканера и нет проверки подлинности кодов в ГИС МТ.
- Нет генерации изображений штрихкодов.
- Нет профилей товарных групп ЧЗ (решение пользователя).

## Документация

- [AGENTS.md](AGENTS.md) — правила разработки, этапы, решения.
- [docs/architecture.md](docs/architecture.md) — архитектура и потоки данных.
