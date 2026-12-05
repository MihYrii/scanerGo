# Архитектура

```text
cmd/eanscanner        — точка входа, signal handling
internal/app          — жизненный цикл, очередь, отправка, проверка порта
internal/gui          — одно окно Fyne
internal/serial       — PTY, termios, flock, ссылки, RX/TX
internal/protocol     — Classify, Build (AIM/Terminator), ConvertGS, HEX/ASCII
internal/storage      — config.json, queue.json, атомарная запись
internal/logger       — slog + ротация
```

## Поток отправки

```text
очередь (строка) -> SendLine:
  1. убрать \r
  2. если ConvertGS: [GS]/<GS>/\x1D -> 0x1D
  3. Classify: EAN / DataMatrix / GS1 DataMatrix
  4. Build: ]d2 (если GS1 и AIM) + payload + terminator
  5. serial.Send -> PTY master -> target app (slave)
```

## Порт

- `serial` создаёт PTY и публикует две ссылки в runtime-каталоге:
  `ttyScanner` и `ttyUSB99`.
- Статическую `/dev/ttyUSB99 -> /run/user/<UID>/eanscanner/ttyUSB99`
  создаёт пользователь/скрипт от root один раз.
- Целевая программа сканирует `/dev/ttyUSB*`, выбирает `ttyUSB99`.
- Эмулятор пишет в master, никогда не открывает slave на запись.

## Очередь

- Одна строка = один код.
- «Считать» сохраняет текст очереди в `queue.json`.
- «Сканировать один» — последняя строка.
- «Сканировать все» — строки сверху вниз (1 → 2 → 3).
- Задержки отдельные для одиночного скана и пакета.
