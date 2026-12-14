# kaxion-proxy · kaxiom

Helpful-клиент для Minecraft Bedrock Edition, работающий как **NetherNet (WebRTC) MITM relay**.
Написан на Go с использованием [`gophertunnel`](https://github.com/Sandertv/gophertunnel)
(ветка с поддержкой NetherNet / `go-nethernet`) и TUI в стиле Claude Code
(Bubble Tea + Lip Gloss).

```
Minecraft Bedrock ──NetherNet──▶ kaxiom relay ──NetherNet──▶ upstream server
   (ваш телефон/ПК)               (модули пакетов)          (dial от Xbox-аккаунта)
```

## Возможности

- **Вход в Xbox** через device-code flow Microsoft (`/login`): ссылка + код, токен
  кэшируется в `%AppData%\kaxiom\token.json`, авто-обновление refresh-токена,
  определение геймертега / XUID / UUID через Minecraft auth chain.
- **Relay**: signaling-сервер NetherNet (HTTP или HTTPS) + игровой listener
  gophertunnel. Клиент из Minecraft подключается к relay по адресу
  `http://<lan-ip>:19132` (NetherNet), relay сам dial-ит upstream с вашим
  Xbox-аккаунтом (PlayFab → multiplayer token → identity), прокидывает
  `StartGame`/`DoSpawn` и дальше гоняет пакеты в обе стороны.
- **Два транспорта upstream**: `http(s)://…` — NetherNet-сервер (WebRTC);
  `host:port` или `raknet://host:port` — классический RakNet-сервер (Lifeboat,
  CubeCraft, Hive, NetherGames…). Для популярных серверов есть короткие алиасы:
  `/remote lifeboat` → `raknet://play.lbsg.net:19132`.
- **Модули (изменение пакетов)** — пайплайн `modules.Manager.Process`, в котором
  каждый включённый модуль может пропустить (`Pass`), заменить (`Replace`) или
  удалить (`Drop`) пакет. Включение/выключение применяется на лету ко всем сессиям.
- **TUI**: вкладки Chat / Account / Proxy / Modules / Device / Logs, спиннер,
  prompt в рамке, статус-чипы, горячие клавиши, история логов.
- **External overlay (только Windows)**: прозрачное click-through окно поверх
  Minecraft (`WS_EX_LAYERED | WS_EX_TRANSPARENT | WS_EX_NOACTIVATE | WS_EX_TOPMOST`,
  перекрывает клиентскую область окна Minecraft, per-monitor DPI aware).
  Включается командой `/test-clickgui on` (или `.test-clickgui on` в игре) и
  сохраняется в `config.json` (`overlay`). Окно **показывается только пока
  Minecraft — активное (foreground) окно**: при переключении в Telegram, браузер
  и т.п. overlay прячется и возвращается при возврате в игру. Интерактивного
  ClickGUI в overlay нет — GUI это `.openconfig` в игре (категории → модули →
  экран модуля → значение). Поверх игры рисуются **ESP** и элементы **HUD**
  (Watermark, ArrayList, Coordinates — каждый отдельный модуль). Движение между
  сетевыми тиками (20 Гц) сглаживается: позиция/поворот камеры и позиции
  сущностей экстраполируются на 60 fps по последним двум сэмплам, поэтому ESP не
  дёргается и не отстаёт при повороте камеры. Текст рендерится через GDI, фигуры
  — программно в premultiplied BGRA DIB, вывод — `UpdateLayeredWindow`.

## Сборка и запуск

Нужен Go 1.25+ (проверено на 1.27).

```powershell
go build -o kaxiom.exe .
.\kaxiom.exe
```

## Команды в TUI

Всё управление — через prompt внизу (как в Claude Code). `Tab` / `Shift+Tab`
переключают вкладки, `Enter` на пустом prompt — основное действие вкладки.

| Команда | Что делает |
| --- | --- |
| `/login`, `/logout` | вход через Microsoft device code / выход и удаление токена |
| `/listen <addr>` | адрес signaling-сервера relay (по умолчанию `:19132`) |
| `/remote <target>` | upstream: `lifeboat` (алиас), `host:19132` / `raknet://host:19132` (RakNet) или `http(s)://host:port` (NetherNet) |
| `/connect`, `/disconnect` | запустить / остановить relay |
| `/ping` | запросить статус remote-сервера (название, игроки, версия) |
| `/debug [on\|off]` | режим отладки: в лог-файл и Logs-вкладку пишется всё — каждый пакет в обе стороны, сырые пакеты upstream-соединения во время логина (id, длина, hex-превью), шаги dial (DNS, попытки по IP, MTU, тайминги StartGame/DoSpawn), внутренние логи RakNet и auth |
| `/mtu <n>` | кэп MTU для RakNet-upstream (по умолчанию `1400`, `0` — без кэпа) |
| `/attempts <n>` | сколько раз пробовать upstream-dial с новым DNS-резолвом (по умолчанию `3`, 1..10) |
| `/use <module>` | переключить модуль, напр. `/use PacketLogger` |
| `/test-clickgui [on\|off]` | включить/выключить внешний Windows-overlay (ESP + HUD; алиасы `/clickgui`, `/overlay`); без аргумента — переключить. Состояние сохраняется в `config.json` (`overlay`). Окно видно только когда Minecraft в фокусе |
| `/say <text>` | отправить сообщение в чат через relay |
| `/clear`, `/help`, `/quit` | очистить транскрипт, справка, выход |

Обычный текст без `/` отправляется как чат-сообщение через relay.

### Вкладки

- **Chat** — транскрипт команд и ответов kaxiom.
- **Account** — статус входа, ссылка и код устройства, геймертег/XUID/UUID.
  `Enter` — войти или обновить профиль; при активном входе `o` — открыть ссылку,
  `c` — скопировать код, `Esc` — отменить.
- **Proxy** — статус relay, адрес для подключения из Minecraft, remote, счётчики
  клиентов и пакетов. `Enter` — старт/стоп.
- **Modules** — список модулей, `↑/↓` выбор, `Enter` — вкл/выкл.
- **Device** — отдельное окно для **DeviceSpoofer**: `↑/↓` выбор строки,
  `Enter` — вкл/выкл модуль, переключить bool, перебрать enum или открыть ввод
  значения (текст/число) в prompt; `Esc` отменяет ввод. Изменения сразу
  сохраняются в `config.json` и применяются на следующем upstream-dial.
- **Logs** — лог relay и модулей, `↑/↓`, `PgUp/PgDn`.

## Как подключиться из Minecraft

1. `/login` — откройте ссылку, введите код, дождитесь `Signed in as ...`.
2. `/remote <target>` (можно проверить `/ping`).
3. `/connect` (или `Enter` на вкладке Proxy).
4. В Minecraft Bedrock той же версии протокола, что и relay: **Play → Servers →
   Add Server**, адрес — `Join URL` с вкладки Proxy (напр.
   `http://192.168.1.50:19132`), и заходите.

Upstream-сервер видит игроком ваш Xbox-аккаунт; пакеты от клиента Minecraft
проходят через модули.

### Целевой сервер Lifeboat

```
/login
/remote lifeboat        # → raknet://play.lbsg.net:19132
/ping                   # проверить: название, игроки, версия, протокол
/connect
```

Lifeboat (`play.lbsg.net:19132`) работает по RakNet, поэтому relay dial-ит его
по RakNet, а клиент Minecraft по-прежнему заходит на relay по NetherNet `Join URL`.
Алиасы: `lifeboat`/`lbsg`, `cubecraft`, `hive`, `nethergames`, `gamepe`;
любой другой сервер — `/remote host:port` или `/remote raknet://host:port`.

### Если застряло на «Поиск сервера…» / «Потеряно соединение с relay»

```
/debug
# воспроизвести проблему (зайти с Minecraft на relay)
/debug off
```

Пока `/debug` включён, в `%AppData%\kaxiom\logs\debug-YYYYMMDD-HHMMSS.log`
(и на вкладке Logs) пишется:

- `upstream dial: play.lbsg.net:19132 resolved to …` — какие IP вернул DNS;
- `upstream dial: attempt 1/N → IP:19132` и результат каждой попытки;
- `raw id=… len=… src → dst <hex>` — сырые пакеты upstream-соединения, включая
  `RequestNetworkSettings`, `NetworkSettings`, `Login` и ответ сервера;
- `C→S #id …` / `S→C #id …` — каждый пакет после логина;
- `StartGame → client done/failed`, `DoSpawn → upstream done/failed` с таймингами;
- `auth: …`, `raknet: …` — внутренние шаги входа и RakNet.

Как устроен upstream-dial (RakNet) и что делает kaxiom:

- **Ротация DNS.** Крупные сети (Lifeboat) публикуют несколько A-записей и отдают
  по одному IP на запрос; системный резолвер кэширует один адрес, и им может
  оказаться «зависший» узел (`dial … context deadline exceeded`). kaxiom на каждую
  попытку резолвит хост заново, параллельно спрашивая системный резолвер и
  публичные DNS напрямую по UDP (`1.1.1.1`, `8.8.8.8`, `9.9.9.9`, `77.88.8.8`,
  в обход кэша ОС), и собирает все уникальные адреса.
- **3 попытки по умолчанию** (`dial_attempts` в `config.json`, `/attempts <n>`):
  адреса перебираются по очереди; упавшие адреса уходят в конец списка, а
  последний удачный IP хоста кэшируется и в следующий раз пробуется первым.
- **Таймаут «тишины» 15 с на адрес.** Если сервер вообще не отвечает на
  Minecraft-логин (завис на handshake), адрес бросается через 15 с и берётся
  следующий — не нужно ждать общего таймаута. Если сервер ответил, на логин,
  шифрование и ресурс-паки даётся до 45 с (первый вход с паками занимает ~20 с).
- **Явный отказ сервера не ретраится.** Если сервер ответил `DisconnectError`
  (например, `Guests are not supported`, несовпадение версии, бан) — это сразу
  финальная ошибка, другие адреса и попытки не перебираются.
- **VPN/туннель с MTU < 1500** — первые MTU-пробы RakNet (~1492 байта)
  фрагментируются и режутся. По умолчанию MTU ограничен `1400`; если не
  помогло — `/mtu 1200`.
- Общий бюджет dial — 90 с на все попытки; каждая строка `upstream dial: …`
  пишется в лог (и в файл при `/debug`).

Файл лога содержит превью логин-пакетов (JWT), не делитесь им публично.

### Сохранение аккаунта

После завершения входа токен сразу пишется в `%AppData%\kaxiom\token.json`
(там же профиль), а обновлённые токены перезаписываются автоматически. При
следующем запуске kaxiom сам подхватит сессию и обновит профиль в фоне — `/login`
заново не нужен. Удаляется сессия только командой `/logout` (или удалением файла).

## Модули

| Модуль | Категория | Настройки | Описание |
| --- | --- | --- | --- |
| Packet Logger | Debug | — | логирует пакеты relay (кроме movement/chunk-спама) |
| ChatBypass | Chat | `mode` (Unicode/RandomUnicode), `chance` | заменяет ASCII-символы исходящего чата на полноширинные Unicode-двойники (U+FF01…), чтобы не срабатывали фильтры; `Unicode` — все символы, `RandomUnicode` — каждый с вероятностью `chance`; обновляет и `FilteredMessage` |
| Chat Suffix | Chat | `suffix` | добавляет ` ᴋᴀxɪᴏᴍ` к исходящим chat-сообщениям |
| Auto Respawn | Misc | — | сразу подтверждает респавн по `Respawn(ReadyToSpawn)` |
| SetTime | Visual | `time` (0..24000, по умолч. 6000) | время суток на клиенте: `SetTime` от сервера заменяется на `time`, значение сразу пушится клиенту на `PlayerAuthInput` (троттлинг 3 с). Алиасы: `timechanger`, `Time Changer` |
| Velocity | Combat | `mode` (Cancel/Simple/Threshold), `horizontal`, `vertical`, `threshold` | `SetActorMotion` для локального игрока — Cancel (дроп), Simple (масштаб по горизонтали/вертикали), Threshold (дроп только если скорость выросла больше порога; касание земли сбрасывает эталон) |
| AirJump | Motion | `speed_multiplier` (1), `max_base_speed` (0.25) | пока зажат прыжок — инжектит `SetActorMotion` вверх (0.42 на первом тике, дальше `delta.Y`) и умножает горизонтальную скорость; первый тик уходит и клиенту (если в воздухе), и серверу. Базовая скорость для множителя ограничена `max_base_speed` (блоков/тик), а цепочка прыжков без касания земли переиспользует базу предыдущего буста, поэтому скорость не растёт от прыжка к прыжку и не разгоняется в фазе удержания ( `airjump: local=… delta=… base=… → speed=…` в `/debug`) |
| AimAssist | Combat | `mode` (Silent/Camera), `range` (12), `target_single`, `raycast`, `players_only`, `aim_height_offset` (-0.35), `smooth_motion` (true), `smooth_speed` (15) | Цель — ближайший по угловой ошибке игрок в радиусе (`RotationTo`), с гистерезисом 2°; `Target Single` держит одну цель; `Smooth Motion` ограничивает доворот `smooth_speed` град/тик. **Silent** (по умолчанию): переписывается только ротация (Pitch/Yaw/HeadYaw/Interact) в исходящем `PlayerAuthInput` — сервер видит прицел на цель, камера не двигается, движение (позиция, delta, флаги) и пакеты не трогаются вообще. **Camera**: на каждый `PlayerAuthInput` предсказывается следующий тик движения и клиенту шлются `MovePlayer` TELEPORT (предсказанная позиция + ротация) и `SetActorMotion` — камера реально доворачивается, но движение в эти тики меняется. `Raycast` без данных о блоках мира пока игнорируется |
| ClickTP | Motion | — | клик по блоку (`UseItem`/ClickBlock) → клиенту `MovePlayer`-телепорт на центр блока + 2.62 вверх с текущей ротацией (cause Command) |
| Disabler | Misc | `mode` (CubeCraft/Lifeboat), `auto_retoggle`, `retoggle_delay` | CubeCraft — каждый `PlayerAuthInput` заменяется серверу на `NetworkStackLatency` (timestamp = tick×10⁶), Auto Retoggle раз в N секунд выключает/включает модуль на 150 мс; Lifeboat — прыжковые флаги + понижение Y на `counter/11` (11-фазный цикл), если игрок не стоит на земле |
| FastBreak | Misc | `level` | клиенту `MobEffect` Haste (amplifier = level−1, 420 тиков) на каждом 20-м тике |
| AntiBadEffects | Visual | `night_vision`, `no_hurt_cam`, `no_fire`, `remove_blindness`, `remove_darkness`, `remove_nausea` | держит Night Vision, дропает `ActorEvent(Hurt)` локального игрока, снимает флаг ON_FIRE из `SetActorData`, блокирует `MobEffect` Blindness/Darkness/Nausea и шлёт REMOVE для них |
| FakeXP | Visual | `interval`, `levels` | раз в `interval` мс шлёт клиенту `ActorEvent(PLAYER_ADD_XP_LEVELS)` на `levels` уровней (визуал) |
| Animator | Misc | `animation` (10 вариантов), `interval`, `server_bound`, `client_bound` | раз в `interval` мс шлёт `ActorEvent` с выбранной анимацией (тотем, Shake Wet, еда, плавание, дым смерти, Guardian Attack, прыжок, смерть, сердечки, трава) на сервер и/или клиенту |
| WeatherChanger | Visual | `weather` (Clear/Rain/Thunderstorm) | дропает серверные weather-`LevelEvent` (3001–3004), на каждый `PlayerAuthInput` (троттлинг 10 мс) шлёт клиенту STOP_RAINING/STOP_THUNDERSTORM (+ START_RAINING/START_THUNDERSTORM для Rain/Thunderstorm) |
| Speed | Motion | `mode` (Simple/Motion), `speed` (0.05..1.0), `jump`, `fake_sprint`, `reset_motion` | на каждый `PlayerAuthInput` считает направление `yaw + atan2(-mx, my)` и шлёт клиенту `SetActorMotion` (tick=0, runtime ID локального игрока) для локальной сущности; Simple — вертикаль `jump` на земле / `delta.Y` в воздухе, Motion — `delta.Y-0.05` в воздухе и сброс горизонтали после 3 тиков без ввода; Fake Sprint добавляет `START_SPRINTING`/`STOP_SPRINTING` во флаги ввода. Ввод берётся из `AnalogueMoveVector` (тач/геймпад), а если он нулевой (клавиатура на Windows/Linux) — из флагов `Up/Down/Left/Right` (+ диагонали), как в WASD |
| ESP | Visual | `mode` (None/Brackets/RoundBox/Glow), `tracers`, `tracer_position` (Top/Center/Bottom), `fov` (60, вертикальный FOV = как в настройках игры), `stroke_width` (2), `rainbow`, `color` (#3D9ADC), `all_objects`, `hide_in_ui`, `move_prediction`, `name_tags` (true), `name_tag_size` (13) | overlay-only, порт ESP 1:1 из референса: проецирует все 8 углов 3D-бокса (0.6×1.8 для игроков, 0.6×1.0 для сущностей при All Objects) перспективной матрицей с вертикальным FOV из `fov` (поставь значение как ползунок FOV в Minecraft); `Brackets` — полупрозрачная заливка + тёмный контур + мягкий акцентный контур + яркие угловые скобки, `RoundBox` — залитый скруглённый бокс, `Glow` — свечение + заливка, `None` — без боксов; `tracers` — линия от Top/Center/Bottom экрана к центру бокса; `move_prediction` — линия и круг предсказанной следующей позиции (delta ±0.35); `name_tags` — ник игрока над боксом на тёмной скруглённой плашке; `rainbow` — HSV-цикл 2 с; `all_objects` — все отслеживаемые сущности, а не только игроки; `hide_in_ui` оставлен для совместимости настроек (overlay и так скрыт, когда игра не в фокусе). Работает при включённом overlay (`/test-clickgui on`) |
| Watermark | HUD | `color_mode` (Gradient/Custom), `rainbow_speed` (1), `custom_color` (#D97757), `font_style` (Bold/Regular/Italic/Bold Italic), `font_size` (14), `pos_x` (20), `pos_y` (20) | overlay-only, элемент HUD как отдельный модуль (настройки Watermark из референса): рисует `kaxiom v0.1.0` в позиции Pos X/Pos Y; `Gradient` — анимированный радужный градиент по символам (скорость `rainbow_speed`), `Custom` — сплошной `custom_color` |
| ArrayList | HUD | `sort_mode` (Length/Alphabetical/Category), `position` (Top Right/Top Left/Bottom Right/Bottom Left/Custom), `custom_x`/`custom_y` (20), `animations` (true), `animation_speed` (300 мс), `font_style`, `font_size` (14), `spacing` (2), `color_mode` (Rainbow/Custom/Hue), `rainbow_speed` (1), `hue` (0.5), `custom_color` (#6200EE), `show_background` (true), `background_color` (#B2000000), `show_border` (true), `border_top`/`border_bottom`/`border_left`/`border_right` (false/false/true/false) | overlay-only, отдельный модуль (настройки ArrayList из референса): список включённых модулей (кроме себя), сортировка по длине/алфавиту/категории, привязка к углу или координатам, выезд строк за `animation_speed`, фон/цвет фона (#AARRGGBB), рамка и отдельные стороны, цвет акцента — радуга/свой hex/фиксированный hue |
| Coordinates | HUD | `show_rotation` (true), `color` (Accent/White/Green/Aqua/Yellow), `font_size` (14), `offset_x`/`offset_y` (12) | overlay-only, отдельный модуль: XYZ (и Yaw/Pitch при Show Rotation) в левом нижнем углу с тёмной плашкой и акцентной полосой |
| DeviceSpoofer | Misc | `device_model` (пресеты/Custom), `custom_model`, `device_os`, `device_id_mode` (Keep/Stable random/Random each login/Custom), `custom_device_id`, `random_id_mode`, `stable_seed`, `language`, `gui_scale` | подменяет `login.ClientData` перед каждым upstream-dial (хук `relay.Config.AdjustClientData`): модель, DeviceID (стабильный 32-hex из sha256(`stable_seed`+модель), случайный на каждый вход или свой), ClientRandomID, язык, GUI scale, ОС. Настраивается на вкладке **Device** в TUI. При Xbox-входе gophertunnel принудительно ставит `DeviceOS=Android` в login-цепочке, поэтому ОС на сервере всё равно будет Android, а модель/ID/язык подменяются |

Включение из TUI: `Tab` → Modules → `Enter`, либо `/use TimeChanger` / `/use speed`
(алиасы и регистр не важны). Переключатель действует сразу на все активные сессии,
состояние и значения настроек сохраняются в `config.json` (`modules`,
`module_values`).

Настройки меняются:
- из TUI и `/`-команд: `/use` только переключает; значения — через in-game
  команды/форму или правкой `module_values` в `config.json`;
- из игры: `.set <module> <setting> <value>`, `.settime <ticks>`, `.speed <value>`;
- через `.openconfig` — интерактивная форма (NPC-GUI).

Чтобы убедиться, что модуль сработал, включи `/debug` — в логе появятся строки
`S→C #N SetTime(time=18000)` → `S→C (rewritten) … SetTime(time=6000)`,
`SetActorMotion(...)`, `module Speed → true (in-game command)` и т.п.

Новый модуль — это тип с методами `Name/Category/Description/Settings` и
`Handle(env, dir, pk, vals) ([]packet.Packet, Verdict)` в одном из пакетов
`internal/modules/impl/<категория>` (один модуль — один файл); его регистрирует
`Register(m)` этой категории. Паника внутри модуля перехватывается пайплайном и
не роняет relay.

## Команды из игры (чат с точкой)

Пишешь в чат Minecraft сообщение, начинающееся с `.` — relay перехватывает его
(на сервер оно не уходит и модулями не обрабатывается) и отвечает в чат
сообщением `[kaxiom] …`. Синтаксис в духе открытых MITM-клиентов вроде
[MuCuteClient](https://github.com/OpenMITM/MuCuteClient).

| Команда | Что делает |
| --- | --- |
| `.help` | список команд |
| `.modules` | модули, их состояние и текущие настройки |
| `.speed on` / `.speed off` | включить/выключить Speed |
| `.speed` | статус и настройки Speed (без аргумента — показать) |
| `.speed 0.35` | выставить `speed` и включить Speed (значение клампится в 0.05..1.0) |
| `.settime 13000` | выставить `SetTime.time=13000` и включить SetTime |
| `.settime on|off`, `.settime` | включить/выключить / показать состояние |
| `.set <module> <setting> <value>` | изменить настройку: `.set speed mode Motion`, `.set speed jump 0.2`, `.set chatsuffix suffix \| hi` |
| `.<module> [on|off]` | переключить любой модуль: `.autorespawn`, `.speed on`, `.packetlogger off`, `.esp on`, `.watermark on`, `.arraylist on`, `.coordinates on`, `.devicespoofer on` |
| `.test-clickgui on\|off` | включить/выключить внешний Windows-overlay (алиасы `.clickgui`, `.overlay`; в игре работает и `/test-clickgui on`); без аргумента — переключить; то же, что `/test-clickgui` в TUI |
| `.openconfig` | открыть GUI конфига: **категории** (Combat, Motion, Visual, HUD, Misc, Chat, Debug) → список модулей категории → экран модуля → значение; каждый тап применяется сразу (см. ниже) |

### `.openconfig` — GUI: категории → список модулей → экран модуля → ползунок

Это единственный GUI клиента (интерактивного ClickGUI в overlay нет). Конфиг
разделён на уровни (FormID `0x6B617869` «kaxi», ответы на чужие формы сервера с
другими ID идут дальше как обычно):

1. **Категории** — `ModalFormRequest` типа `form` (как сайдбар ClickGUI):
   `Combat`, `Motion`, `Visual`, `HUD`, `Misc`, `Chat`, `Debug` (с числом
   модулей и включённых) и `Close`. Тап открывает список модулей категории.
2. **Список модулей категории** — `form`: кнопка на каждый модуль категории
   (`§lSpeed§r §aON`), `← Back to categories` и `Close`.
3. **Экран модуля** — `form` с кнопками, в тексте которых текущие значения:
   `Enabled: ON (tap to turn off)`, `Mode: Simple (tap → Motion)`,
   `Speed: 0.1 (tap to change)`, `Fake Sprint: ON (tap to toggle)`,
   `← Back to modules`. **Каждый тап применяется сразу** (модуль вкл/выкл,
   bool переключается, enum перебирается по кругу, Back возвращает к списку
   категории) — экран тут же перерисовывается с новым состоянием.
4. **Попап значения** — `custom_form` ровно с одним контролом и без label'ов:
   `slider` для чисел (`Speed 0.05..1.0`, `Jump -1..2`, `Time 0..24000`) или
   `input` для строк (`Suffix`). После Submit значение применяется
   (валидация + клампинг), в чат приходит `Speed.speed = 0.35`, и открывается
   экран модуля с обновлённым значением. Ответ — массив из одного элемента;
   число принимается как JSON-число, как строка (`"0.35"`) и как объект
   `{"value": 0.35}` / `{"index": …}`, так что формат ответа клиента больше
   не может «сдвинуть» или сломать разбор (раньше вылезали
   `mode must be one of…` / `time must be a number`).

**ESC = применить автоматически.** Bedrock при закрытии формы крестиком/ESC
присылает только `null` без значений, поэтому «Сохранить»-кнопки нет вообще:
всё, что ты натыкал (вкл/выкл модулей, bool, enum), уже применено и сохранено в
`config.json` в момент тапа. ESC просто поднимается на уровень выше
(попап → экран модуля → список категории → категории → закрыто с сообщением
`Config closed — changes were applied as you tapped them.`). В попапе
ползунка/текста ESC отменяет только это одно значение и возвращает на экран
модуля.

Тайминги: форма отправляется через ~350 мс после `.openconfig` (пока в игре
закрывается чат, иначе клиент молча отвечает `UserBusy` и форма не
показывается); ответы `UserBusy` переотправляются каждые 450 мс в течение
10 секунд; переходы между экранами — через ~120 мс. При `/debug` в лог пишутся
причина отмены (`reason=…`) и сырой ответ формы (`data=[…]`).

Проверить в игре можно так: `.settime 18000`, затем `.speed on`, затем
`.speed 0.3` — или всё то же самое через `.openconfig`. При включённом `/debug`
Speed пишет в лог строки вида
`speed: input=keys (0.00,1.00) yaw=0.0 deltaY=0.00 ground=true mode=Simple → motion=(0.000,0.000,0.300)`
(первые 2 тика движения и далее раз в 2 секунды) — по ним видно, какой источник
ввода используется (`analogue`/`keys`) и какая скорость уходит клиенту.

## Структура

```
main.go                          запуск Bubble Tea программы
internal/config/config.go        config.json в %AppData%\kaxiom
internal/auth/                   device-code вход, кэш токена, профиль Xbox, TokenSource
internal/packs/                  проверка data_info / chunk_bounds ресурс-паков

internal/relay/                  MITM relay (сеть и сессия)
  manager.go                     Manager, Config, State, Start/Stop, acceptLoop, BroadcastChat
  nethernet.go                   downstream signaling + listener; upstream-dial и ping NetherNet
  raknet.go                      upstream RakNet: MTU-кэп, ротация DNS, 3 попытки, debug-лог
  session.go                     handle(), clientEnv, login hand-over, relay-циклы
  ping.go                        NormalizeRemote, TransportOf, Ping, алиасы, LocalIPs
  packcache.go                   кэш ресурс-паков на диске

internal/overlay/                внешний прозрачный overlay поверх Minecraft (Windows)
  world.go                       World, Store со сглаживанием между тиками, Camera.Project (FOV из настроек)
  renderer.go                    программный рендер в premultiplied BGRA (фигуры, round-rect, круг, HSV, альфа)
  render.go                      Frame: ESP (референса), Watermark, ArrayList (анимации), Coordinates
  service.go                     Service (SetEnabled/Close), платформенный интерфейс
  overlay_windows.go             Win32 layered-окно (click-through, topmost), детект foreground-окна Minecraft, UpdateLayeredWindow
  text_windows.go                GDI-текст (Segoe UI, coverage→alpha) в scratch DIB
  winapi_windows.go              Win32/GDI procs, константы и структуры
  overlay_other.go               заглушка для не-Windows сборок

internal/control/                in-game управление из чата Minecraft
  handler.go                     Handler, тайминги, состояние форм на игрока
  commands.go                    "."-команды (.help, .speed, .settime, .set, …)
  formflow.go                    поток форм: показ, busy-retry, разбор ответов, тапы
  formbuild.go                   сборка форм (список модулей, экран модуля, попап)

internal/modules/                ядро модулей, без реализаций
  module.go                      Module, Setting, Values, Direction, Verdict, Env
  manager.go                     реестр, вкл/выкл, значения, Process, aliases, onChange
  settings.go                    валидация/clamp, FormatValue, SummarizeValues
  state.go                       PlayerState, EntityTracker, RotationTo
  input.go                       MoveInput (analogue + WASD), WithInputFlag
  describe.go                    Describe(packet)
  moduletest/                    фейковое окружение для тестов модулей
  impl/                          реализации: один модуль — один файл
    all/all.go                   Register(m) — собирает все категории
    chat/                        chatsuffix.go, chatbypass.go
    combat/                      velocity.go, aimassist.go
    motion/                      speed.go, airjump.go, clicktp.go
    misc/                        autorespawn.go, disabler.go, fastbreak.go, animator.go, devicespoofer.go
    visual/                      settime.go, antibadeffects.go, fakexp.go, weather.go, esp.go
    hud/                         register.go, watermark.go, arraylist.go, coordinates.go (отдельные HUD-модули)
    debug/                       packetlogger.go

internal/ui/                     Bubble Tea TUI
  model.go, update.go, events.go, commands.go, debug.go, layout.go, styles.go
  views_chat.go, views_account.go, views_proxy.go, views_modules.go, views_device.go, views_logs.go
```

Зависимости направлены «внутрь»: `relay` и `control` знают только `modules`
(плюс `relay` читает `overlay.World` для снимка сессии и вызывает хук
`Config.AdjustClientData`); `control.Handler.Handle` подключается к relay хуком
`Config.Control` при сборке в `ui.New`; реализации модулей (`modules/impl/*`)
зависят только от ядра `modules`. `overlay` зависит от `modules` и не трогает
пакеты; `ui` связывает `overlay.Service`, `relay.Config.AdjustClientData` и
`control`.

## Проверки

```powershell
go vet ./...
go test ./...
# живая проверка старта device-code flow у Microsoft (логин не завершается):
$env:KAXIOM_LIVE_AUTH="1"; go test ./internal/auth -run TestLiveDeviceCodeStart -v
# живой ping Lifeboat по RakNet + проверка dial до стадии логина:
$env:KAXIOM_LIVE_PING="1"; go test ./internal/relay -run 'TestLive' -v
```

## Ограничения и что дальше

- Полный вход в Xbox и подключение к реальному серверу требуют вашего браузера и
  актуальной версии игры; в автотестах проверены старт device-code flow, парсинг
  цепочки токенов, сохранение/восстановление сессии, запуск/остановка
  signaling+listener и ping Lifeboat по RakNet. gophertunnel v1.64.1 поддерживает
  протокол 2259 (1.26.70) — именно его сейчас отдаёт Lifeboat.
- TLS для signaling (`config.json`: `tls_cert`, `tls_key`) поддержан в коде, но
  по умолчанию relay поднимает HTTP.
- Speed/SetTime — клиентские (меняют то, что видит/делает ваш клиент); античиты
  Lifeboat/CubeCraft могут их детектить, используйте на свой риск.
- **Кэш ресурс-паков**: паки, скачанные с upstream-сервера, сохраняются в
  `%AppData%\kaxiom\packs\<uuid>_<version>.mcpack` (обёртка `packCache` над
  `minecraft.DirResourcePackCache`) и при следующих заходах берутся с диска —
  первый вход быстрее не становится, повторные заметно быстрее. Чистые функции
  проверки `data_info` и `chunk_bounds` лежат в `internal/packs` с тестами.
- Модулей 21 (см. таблицу выше); не реализованы KillAura, Scaffold, Fly, NoFall,
  AutoTool, ChestStealer и т.п.
- **Overlay только под Windows** (Win32 layered window + GDI); на других ОС
  `overlay.Service` — пустышка, команда `/test-clickgui` переключает только
  флаг. Overlay рисует только то, что видно из пакетов relay: других игроков и
  сущностей (AddPlayer/AddActor/MoveActorAbsolute/Delta), локальную
  позицию/ротацию; рельеф и блоки не рендерятся (`Raycast` у AimAssist и `ESP`
  работает без проверки видимости стенами). Окно overlay показывается только
  когда Minecraft — foreground-окно. Для работы ESP/HUD включи соответствующие
  модули (`.esp on`, `.watermark on`, `.arraylist on`, `.coordinates on`) и
  overlay (`/test-clickgui on`). FOV у ESP — вертикальный FOV как ползунок FOV
  в настройках Minecraft (по умолчанию 60). `hide_in_ui` у ESP пока не
  определяет открытый инвентарь/чат (relay этого не видит) и фактически
  дублирует скрытие при потере фокуса.
- **DeviceSpoofer** подменяет `ClientData` (модель, DeviceID, ClientRandomID,
  язык, GUI scale), но при входе через Xbox-токен gophertunnel принудительно
  выставляет `DeviceOS=Android` в login-цепочке — сервер увидит Android.
