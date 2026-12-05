# EANScannerEmu Serial

Эмулятор сканера штрихкодов для Linux Mint. Приложение создаёт виртуальный
последовательный порт (PTY) и передаёт в него EAN-8/EAN-13 и Data Matrix
(включая GS1 DataMatrix) как последовательность байтов.

Целевая программа открывает порт и читает байты, как от обычного COM-порта.

## Схема порта

```text
scanerGo (PTY master)  <==>  slave (/dev/pts/N)
                                  ^
                                  |
              /dev/ttyUSB99 (статическая ссылка, root один раз)
                                  ^
                                  |
                     целевая программа (выбирает /dev/ttyUSB99)
```

`scanerGo` обновляет пользовательскую ссылку:

```text
/run/user/<UID>/eanscanner/ttyUSB99 -> /dev/pts/N
```

Одноразовая root-настройка статической ссылки:

```bash
sudo ln -s /run/user/$UID/eanscanner/ttyUSB99 /dev/ttyUSB99
```

Имя ссылки настраивается в конфиге (`port_name`, по умолчанию `ttyUSB99`).

## Сборка (Linux Mint)

```bash
sudo apt update
sudo apt install -y build-essential libgl1-mesa-dev xorg-dev
go mod tidy
make build
./bin/eanscanner
```

Запуск — без root.

## Использование

1. Открой целевой программой порт `/dev/ttyUSB99`.
2. Вставь коды в очередь: одна строка = один код.
3. «Считать» — сохранить очередь (без отправки).
4. «Сканировать один» — отправить последний добавленный код.
5. «Сканировать все» — отправить коды по порядку 1 → 2 → 3.
6. Задержки перед одиночным сканом и перед пакетом задаются отдельно.

Порядок передачи: `]d2` (для GS1 DataMatrix, если включено) → payload →
terminator. Текстовые `[GS]`, `<GS>`, `\x1D` преобразуются в байт `0x1D` только
при включённой настройке.

## Тесты

```bash
make test-pure          # protocol / storage / logger, без GUI и PTY
make test               # Linux, с Fyne
make test-integration   # PTY + независимый клиент
make test-load          # 1k/10k отправок
```

## Конфигурация

```text
~/.config/eanscanner-serial/config.json
~/.config/eanscanner-serial/queue.json
~/.config/eanscanner-serial/logs/
```

Очередь сохраняется без изменений; контрольный байт `0x1D` не теряется.

## Документация

- [AGENTS.md](AGENTS.md) — правила разработки и решения.
- [docs/architecture.md](docs/architecture.md) — архитектура и потоки данных.
