package text

var frameworkRussian = map[string]string{
	"lifecycle.group.run":        "Запуск:",
	"lifecycle.group.configure":  "Настройка:",
	"lifecycle.group.maintain":   "Обслуживание:",
	"lifecycle.help.short":       "Справка по любой команде",
	"lifecycle.completion.short": "Создать скрипт автодополнения для выбранной оболочки",
	"lifecycle.flag.help":        "справка по %s",

	"lifecycle.usage.usage":        "Использование:",
	"lifecycle.usage.aliases":      "Псевдонимы:",
	"lifecycle.usage.examples":     "Примеры:",
	"lifecycle.usage.commands":     "Доступные команды:",
	"lifecycle.usage.additional":   "Дополнительные команды:",
	"lifecycle.usage.flags":        "Флаги:",
	"lifecycle.usage.global_flags": "Глобальные флаги:",
	"lifecycle.usage.topics":       "Дополнительные разделы справки:",
	"lifecycle.usage.subcommand":   "[команда]",
	"lifecycle.usage.more":         `Подробнее о команде: {{.CommandPath}} [команда] --help`,

	"lifecycle.instance.held":         "уже работает другой экземпляр (pid %d, %s)",
	"lifecycle.instance.held_unknown": "уже работает другой экземпляр",

	"lifecycle.installation.container":   "образ контейнера",
	"lifecycle.installation.package":     "пакет",
	"lifecycle.installation.development": "dev-сборка",
	"lifecycle.installation.standalone":  "отдельный бинарь",

	"lifecycle.configuration.migrated":        "%s перенесён с версии %d на %d",
	"lifecycle.configuration.read_only":       "%s имеет версию %d и доступен только для чтения: в памяти он перенесён на версию %d; выполни %s config migrate от имени владельца, чтобы обновить файл",
	"lifecycle.configuration.legacy_variable": "задана %s, но эта сборка читает %s",
	"lifecycle.configuration.invalid_value":   "неверное значение %s (источник: %s)",
	"lifecycle.configuration.required":        "нужно задать %s",

	"lifecycle.serve.short": "Запустить сервер на переднем плане",
	"lifecycle.serve.long": `Запускает сервер на переднем плане до SIGINT или SIGTERM.

Эта команда нужна для юнитов systemd и контейнеров. Настройки берутся из
окружения и файла конфигурации (см. "%s config").`,

	"lifecycle.daemon.short": "Запускать сервер в фоне",
	"lifecycle.daemon.long": `Запускает сервер в фоне.

Lock-файл хранит данные о запущенном процессе, поэтому команды находят и
сервер, запущенный через "%[1]s serve". Для systemd и контейнеров используй
"%[1]s serve": супервизору нужен процесс на переднем плане.

Установка из пакета ставит системный сервис. С sudo команды управляют
этим сервисом через его менеджер, а enable и disable включают и
выключают его запуск при загрузке.`,
	"lifecycle.daemon.start.short":         "Запустить сервер в фоне",
	"lifecycle.daemon.stop.short":          "Остановить сервер и дождаться корректного завершения",
	"lifecycle.daemon.restart.short":       "Остановить сервер, если он запущен, и запустить снова",
	"lifecycle.daemon.status.short":        "Показать, запущен ли сервер",
	"lifecycle.daemon.enable.short":        "Запускать сервис пакета при загрузке",
	"lifecycle.daemon.enable.now":          "также запустить сервис сейчас",
	"lifecycle.daemon.disable.short":       "Не запускать сервис пакета при загрузке",
	"lifecycle.daemon.disable.now":         "также остановить сервис сейчас",
	"lifecycle.daemon.started":             "запущен (pid %d), слушает %s",
	"lifecycle.daemon.starting":            "запущен (pid %d), ещё поднимается; см. %s",
	"lifecycle.daemon.stopped":             "остановлен (pid %d)",
	"lifecycle.daemon.not_running":         "не запущен",
	"lifecycle.daemon.start":               "запуск %s",
	"lifecycle.daemon.start_timeout":       "daemon (pid %d) не занял lock экземпляра за %s; см. %s",
	"lifecycle.daemon.waiting_ready":       "жду, пока pid %d запустится (Ctrl+C прервёт запуск)...",
	"lifecycle.daemon.waiting_exit":        "жду завершения pid %d...",
	"lifecycle.daemon.killing":             "pid %d не завершился за %s: завершаю принудительно",
	"lifecycle.daemon.aborting":            "прерываю запуск: останавливаю pid %d (повторный Ctrl+C завершит его принудительно)...",
	"lifecycle.daemon.aborted":             "запуск прерван; pid %d остановлен",
	"lifecycle.daemon.stop_request_failed": "запрос на остановку pid %d не прошёл: %v; завершаю принудительно",
	"lifecycle.daemon.no_stop_event":       "процесс не принимает запросы на остановку; останови его через Ctrl+C в его терминале",
	"lifecycle.daemon.start_failed":        "daemon %s при запуске:\n%s",
	"lifecycle.daemon.start_failed_log":    "daemon %s при запуске; см. %s",
	"lifecycle.daemon.exited":              "завершился",
	"lifecycle.daemon.maintenance":         "команда обслуживания (pid %d) держит экземпляр; дождись её завершения",
	"lifecycle.daemon.no_pid":              "владелец lock-файла не записал pid; повтори попытку",
	"lifecycle.daemon.stop_pid":            "остановка pid %d",
	"lifecycle.daemon.did_not_exit":        "pid %d не завершился за %s",
	"lifecycle.daemon.enabled":             "сервис %s запускается при загрузке",
	"lifecycle.daemon.disabled":            "сервис %s больше не запускается при загрузке",
	"lifecycle.daemon.service_started":     "сервис %s работает (pid %d), слушает %s",
	"lifecycle.daemon.service_waiting":     "ожидание, пока сервис %s закончит запуск...",
	"lifecycle.daemon.service_starting":    "сервис %s ещё запускается; см. %s",
	"lifecycle.daemon.service_failed":      "сервис %s не запустился; см. %s",
	"lifecycle.daemon.service_stopped":     "сервис %s остановлен",
	"lifecycle.daemon.no_service":          "системный сервис не обслуживает %s; для сервиса пакета запусти команду через sudo",
	"lifecycle.daemon.manager_down":        "сервису пакета нужен %s, а он здесь не работает; используй %s serve",
	"lifecycle.daemon.declarative":         "сервисом управляет NixOS: задай services.%s.enable в конфигурации системы",

	"lifecycle.status.short": "Показать состояние сервера",
	"lifecycle.status.long": `Показывает, как установлена программа, и состояние сервера: процесс,
время работы, адрес и версию.

Код выхода 3 означает, что сервер не запущен.`,
	"lifecycle.status.label.installed":        "установка",
	"lifecycle.status.label.service":          "сервис",
	"lifecycle.status.label.updater":          "обновление",
	"lifecycle.status.label.status":           "статус",
	"lifecycle.status.label.mode":             "режим",
	"lifecycle.status.label.pid":              "pid",
	"lifecycle.status.label.uptime":           "работает",
	"lifecycle.status.label.listen":           "адрес",
	"lifecycle.status.label.version":          "версия",
	"lifecycle.status.value.running":          "запущен",
	"lifecycle.status.value.starting":         "запускается",
	"lifecycle.status.value.stopped":          "остановлен",
	"lifecycle.status.value.service_enabled":  "%s, запускается при загрузке",
	"lifecycle.status.value.service_disabled": "%s, не запускается при загрузке",
	"lifecycle.status.value.manager_down":     "%s не работает",

	"lifecycle.version.short":     "Показать версию, коммит, время сборки и способ установки",
	"lifecycle.version.commit":    "коммит:",
	"lifecycle.version.built":     "сборка:",
	"lifecycle.version.installed": "установка:",

	"lifecycle.config.short": "Показать и изменить настройки",
	"lifecycle.config.long": `Показывает и меняет настройки из файла конфигурации.

Без подкоманды открывает интерактивное меню. Файл — это %s, иначе файл
пользователя в каталоге конфигурации XDG, иначе системный файл установки
из пакета. Переменные окружения сильнее файла; "config list" показывает,
откуда взято каждое значение. Изменения применяются после перезапуска
сервера. Старые файлы сами переносятся на текущую версию.`,
	"lifecycle.config.init.short":         "Записать файл конфигурации со всеми значениями по умолчанию в комментариях",
	"lifecycle.config.init.force":         "перезаписать существующий файл",
	"lifecycle.config.get.short":          "Показать действующее значение ключа",
	"lifecycle.config.set.short":          "Записать значение в файл конфигурации",
	"lifecycle.config.unset.short":        "Удалить ключ из файла конфигурации и вернуть значение по умолчанию",
	"lifecycle.config.list.short":         "Показать все ключи со значением, источником и смыслом",
	"lifecycle.config.migrate.short":      "Перенести файл конфигурации на текущую версию",
	"lifecycle.config.migrate.check":      "только перечислить ожидающие переносы; ошибка, если какой-то не пройдёт",
	"lifecycle.config.migrate.current":    "%s актуален (версия %d)",
	"lifecycle.config.migrate.pending":    "ожидает перенос %d: %s",
	"lifecycle.config.unknown_key":        "неизвестный ключ %q: см. %s config list",
	"lifecycle.config.exists":             "%s уже есть: --force перезапишет его",
	"lifecycle.config.write_default":      "запись файла конфигурации",
	"lifecycle.config.wrote":              "записан %s",
	"lifecycle.config.secret":             "%s секретный: он выводится только в терминал",
	"lifecycle.config.file":               "файл %s",
	"lifecycle.config.source.environment": "окружение",
	"lifecycle.config.source.file":        "файл",
	"lifecycle.config.source.default":     "по умолчанию",
	"lifecycle.config.environment_only":   "%s берётся только из окружения",
	"lifecycle.config.not_set":            "%s не задан в %s",
	"lifecycle.config.reset":              "%s сброшен к значению по умолчанию (%s)",
	"lifecycle.config.environment_wins":   "%s также задан в окружении и перекрывает файл",
	"lifecycle.config.restart":            "сервер запущен: перезапусти его, чтобы применить изменение",
	"lifecycle.config.need_terminal":      "меню требует терминал: используй config get, set, unset или list",
	"lifecycle.config.prompt.number":      "Номер (пусто — выход): ",
	"lifecycle.config.prompt.value":       "%s [%s] (пусто — оставить, - — сбросить): ",
	"lifecycle.config.no_item":            "нет такого пункта",
	"lifecycle.config.error":              "ошибка: %v",
	"lifecycle.prompt.read_input":         "чтение ввода",

	"lifecycle.update.short": "Обновить до последнего релиза",
	"lifecycle.update.long": `Обновляет бинарь до последнего релиза %[1]s.

Архив сверяется с контрольными суммами релиза. Новый бинарь должен
сообщить версию релиза и принять файл конфигурации до того, как заменит
старый. Старый бинарь остаётся рядом как %[2]s.prev.

Сервер, работающий в фоне, останавливается и запускается снова на новом
бинаре. Сервер на переднем плане блокирует обновление: сначала останови
его. Контейнеры на месте не обновляются: возьми новый образ.

Установка из пакета обновляется через её пакетный менеджер, с sudo или
doas, если нужен root. Сервис из пакета останавливается перед
обновлением и запускается после него; такое обновление идёт от root.
Scoop не заменяет работающую программу, поэтому update продолжается из
копии в фоне и пишет вывод в журнал обновления.`,
	"lifecycle.update.flag.check":          "только сообщить, есть ли обновление",
	"lifecycle.update.flag.force":          "разрешить откат, переустановку или обновление dev-сборки",
	"lifecycle.update.container":           "обновление отключено в контейнерах: возьми новый образ",
	"lifecycle.update.development_build":   "у сборки %q нет версии релиза: --force установит последний релиз",
	"lifecycle.update.packaged":            "установлено через %[1]s: обновляй через %[1]s",
	"lifecycle.update.handoff":             "%s не обновляет работающую программу: обновляю в фоне, журнал: %s",
	"lifecycle.update.handoff_copy":        "скопировать помощник обновления в %s",
	"lifecycle.update.handoff_start":       "запустить помощник обновления %s",
	"lifecycle.update.handoff_wait":        "дождаться завершения процесса %d",
	"lifecycle.update.via_manager":         "обновляю через %s: %s",
	"lifecycle.update.no_new_package":      "%s - последняя версия в репозитории %s",
	"lifecycle.update.not_in_path":         "после обновления %s не найден в PATH",
	"lifecycle.update.no_release":          "релизов пока нет",
	"lifecycle.update.bad_tag":             "тег релиза %q не является версией",
	"lifecycle.update.available":           "доступно обновление: %s -> %s",
	"lifecycle.update.up_to_date":          "актуальная версия (%s)",
	"lifecycle.update.newer":               "%s новее последнего релиза %s",
	"lifecycle.update.newer_force":         "%s новее последнего релиза %s: --force разрешит откат",
	"lifecycle.update.latest_development":  "последний релиз: %s (у сборки %q нет версии релиза)",
	"lifecycle.update.no_asset":            "в релизе %s нет %s",
	"lifecycle.update.no_checksums":        "в релизе %s нет %s: непроверенный бинарь не устанавливаю",
	"lifecycle.update.running":             "экземпляр %s (pid %d) работает: останови его перед обновлением",
	"lifecycle.update.downloading":         "загружаю %s",
	"lifecycle.update.done":                "обновлено %s -> %s",
	"lifecycle.update.previous":            "прежний бинарь: %s",
	"lifecycle.update.not_applied":         "бинарь не заменён",
	"lifecycle.update.migration_failed":    "бинарь обновлён, но файл конфигурации не переносится",
	"lifecycle.update.restart_failed":      "бинарь обновлён, но сервер не запускается",
	"lifecycle.update.restore_failed":      "старый бинарь не запустился снова",
	"lifecycle.update.binary_no_run":       "новый бинарь не запускается",
	"lifecycle.update.binary_report":       "новый бинарь сообщает %q вместо версии",
	"lifecycle.update.binary_version":      "новый бинарь сообщает %s, ожидалась версия %s",
	"lifecycle.update.configuration_check": "новый бинарь не может перенести файл конфигурации; ничего не заменено:\n%s",
	"lifecycle.update.service_root":        "сервис из пакета обновляется от root: запусти sudo %s update",
	"lifecycle.update.blocked":             "сервер не может обновить себя: %s",

	"lifecycle.agent.short":      "Обновить пакет по запросу его сервиса",
	"lifecycle.agent.root":       "update-agent работает от root",
	"lifecycle.agent.no_service": "update-agent работает рядом с сервисом пакета; %s не относится ни к одному",
	"lifecycle.agent.waiting":    "жду запросов на обновление: %s",
	"lifecycle.agent.requested":  "запрошено обновление",
	"lifecycle.agent.replaced":   "бинарник заменён",
	"lifecycle.agent.restart":    "перезапускаю %s",
}
