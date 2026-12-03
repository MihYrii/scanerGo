# Архитектура

```text
cmd/eanscanner        — точка входа, signal handling, wiring
internal/app          — жизненный цикл, TX/Batch, события, валидация
internal/gui          — Fyne, 4 вкладки, редактор, монитор, настройки
internal/gui/i18n     — каталоги RU/EN без Fyne
internal/serial       — PTY, termios, flock, symlink, RX/TX
internal/barcode      — модель и EAN-валидация
internal/protocol     — Prefix/AIM/Payload/Suffix/Terminator, HEX/ASCII, WriteAll
internal/profiles     — AI-парсер, GS1/scanner профили, менеджер
internal/importer     — TXT/CSV
internal/storage      — JSON, атомарная запись, Base64
internal/logger       — slog + ротация
```

Поток TX:

```text
GUI -> app.SendBarcode -> protocol.Build -> serial.Send -> единственный writer
     -> PTY master -> клиент
```

Поток RX:

```text
клиент -> PTY slave -> PTY master -> serial.readLoop -> app.pumpEvents
       -> GUI monitor + slog
```

PTY владеет только `serial`; GUI не работает с fd. `protocol` — чистые функции,
`storage` — единственный владелец файлов конфигурации/данных, `logger` — логов.
