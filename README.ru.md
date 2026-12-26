# BoxPilot CLI

[English](README.md) · [简体中文](README.zh-CN.md) · Русский · [Руководство](docs/usage.ru.md)

Терминальная программа на Go для управления [sing-box](https://github.com/SagerNet/sing-box). Версия для тестирования. Для новой установки используется отдельный каталог. Старые настройки не импортируются.

## Быстрый старт

Скачайте архив для своей платформы со [страницы выпусков](https://github.com/BillBlueInnit/boxpilot-cli/releases) и сравните SHA-256 с `checksums.txt`. Для предварительных версий используйте `bp self check --prerelease`.

Для сборки нужен Go 1.27 или новее. В Windows соберите `go build -o boxpilot-cli.exe ./cmd/boxpilot-cli` и запустите `.\boxpilot-cli.exe`.

```sh
go build -trimpath -o boxpilot-cli ./cmd/boxpilot-cli
./boxpilot-cli self install
bp
```

При первом запуске откроется мастер настройки. Для работы только через локальный порт используйте `bp init --non-interactive --access off`. Ядро устанавливается отдельно командой `bp core install`. Поддерживаются ссылки, подписки, правила, группы узлов, проверка задержки и вывод JSON.

## Платформы

Для Linux и Windows предусмотрены сборки amd64 и arm64. Для FreeBSD и OpenBSD доступна кросс-компиляция amd64, работу на этих системах ещё нужно проверить. Автоматический режим предпочитает TProxy в Linux, затем TUN, затем локальный HTTP/SOCKS. Для TUN в Windows нужны права администратора.

При включении TProxy подтвердите изменения из второй SSH-сессии в течение 60 секунд. Для TUN таймер отката не предусмотрен. Подробнее в [руководстве](docs/usage.ru.md). [Лицензия MIT](LICENSE).
