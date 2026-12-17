# Terraform Provider для CasperLab

[Релиз 1.0.0](CHANGELOG.md) · [Безопасность](SECURITY.md) · [MIT](LICENSE)

Провайдер версии 1.0.0 читает данные о VPS, услугах и доменах через [API кабинета](https://lk.casperlab.ru/docs/api) и управляет DNS-записями A, AAAA, CNAME и TXT.

## Локальная установка и проверка

Распакуйте архив комплекта в отдельный каталог. Внутри находятся каталог `mirror` с ZIP-пакетами провайдера и каталог `examples`. Оставьте внутренние ZIP-файлы в исходном виде. Сборка для локального тестирования не подписана и не опубликована в Terraform Registry.

Для примера `inventory` создайте в кабинете токен с правами `vps:read`, `services:read` и `domains:read`. Из корня комплекта в PowerShell 7.1+ выполните следующие команды.

```powershell
$env:CASPERLAB_API_TOKEN = Read-Host -MaskInput
terraform -chdir=examples/inventory init "-plugin-dir=../../mirror"
terraform -chdir=examples/inventory validate
terraform -chdir=examples/inventory plan
Remove-Item Env:CASPERLAB_API_TOKEN
```

В Bash задайте переменную через `read -rsp 'Token: ' CASPERLAB_API_TOKEN` и `export CASPERLAB_API_TOKEN`. После проверки выполните `unset CASPERLAB_API_TOKEN`.

Пример выводит количество объектов. Списки доступны через `data.casperlab_vps.all.items`, `data.casperlab_services.all.items` и `data.casperlab_domains.all.items`. Провайдер получает все страницы VPS и услуг. Кабинет возвращает до 500 последних доменов.

## Управление DNS

Для изменений нужен токен с правом `domains:write` и активный домен с управляемой DNS-зоной. В [примере DNS](examples/dns/main.tf) замените демонстрационный адрес на нужный и укажите ID домена из кабинета. Пример команды для домена с ID 42 приведён ниже.

```sh
terraform -chdir=examples/dns init "-plugin-dir=../../mirror"
terraform -chdir=examples/dns plan -var="domain_id=42"
```

Проверьте план перед `apply`. Применение меняет реальные DNS-записи. Для существующей записи сначала используйте импорт с соответствующей конфигурацией.

```sh
terraform -chdir=examples/dns import -var="domain_id=42" casperlab_dns_record.demo "42/A/tf-demo/192.0.2.10"
```

Идентификатор содержит ID домена, тип, поддомен и содержимое записи. Используйте `@` для корня домена. TTL можно задавать только в зонах с поддержкой редактирования TTL. В одной группе записей с одинаковыми именем и типом используйте единый TTL. При ручном изменении содержимого Terraform считает старую запись отсутствующей. Проверьте зону и импортируйте нужную запись перед повторным применением.

Файлы состояния и планы могут содержать IP, домены и содержимое TXT. Храните их отдельно от Git. Секреты в TXT и конфигурацию провайдера не добавляйте.

## Сборка из исходников

Понадобятся Go 1.26.12+, PowerShell. Команда `pwsh -File build.ps1` создаёт пакеты в `dist/mirror`. Для запуска примеров из корня исходников замените `../../mirror` на `../../dist/mirror`.

## Автопродление

[casperlab_service_auto_renew](examples/renew/main.tf) управляет параметром `enabled` существующей услуги по `service_id` с правом services:write. Импорт по ID услуги. При destroy услуга и текущее значение сохраняются. Включение автопродления может привести к будущим списаниям.

## Управление ресурсами в 0.3.0

В [примере](examples/management/main.tf) настраивается расписание копий и создаётся снапшот. Сначала проверьте план. Права чтения нужны и для обновления состояния.

| Ресурс | Параметры и поведение |
|---|---|
| casperlab_vps | Платный заказ через orders, чтение через services. Передайте product_id, region_id, iso_image_id, hostname, публичные ssh_keys и billing_period в месяцах (0 для почасового тарифа). ID ресурса соответствует услуге. vm_id может быть 0 до создания машины. Смена product_id вызывает смену тарифа через vps, reboot по умолчанию false. Для отмены услуги и уничтожения данных сначала отдельно примените allow_destroy = true. |
| casperlab_snapshot | vm_id и name. Создание и удаление выполняются в фоне. Дождитесь окончания операции перед следующим планом. |
| casperlab_backup_settings | vm_id, enabled и schedule со значением daily или weekly. Удаление из конфигурации сохраняет настройки в кабинете. |
| casperlab_firewall | vm_id, enabled, policy_in (ACCEPT или DROP), rules. Каждое правило содержит type (in или out), action, опционально proto, dport, source, comment, enable. Заменяет весь набор. Проверьте доступ по SSH. Destroy сохраняет настройки. |
| casperlab_ssl_auto_renew | certificate_id и auto_renew. Destroy сохраняет настройки. |
| casperlab_webhook | HTTPS url, events, enabled и необязательное description. Destroy удаляет вебхук. Секрет подписи получите в кабинете. URL сохраняется в состоянии Terraform. |

Для разовых действий, включая восстановление копий, покупку домена, работу с паролями хостинга и отправку тикетов, используйте CLI или SDK. При сбое после заказа проверьте услуги перед повтором, чтобы избежать повторной оплаты.

## Диски, сеть и мониторинг в 0.4.0

В [примере инфраструктуры](examples/infrastructure/main.tf) задайте vm_id и проверьте terraform plan. Для применения нужен vps:write. Платные дополнения в примере выключены по умолчанию. При buy_extras = true будут заказаны диск, IPv4 и копии в другом дата-центре.

| Ресурс | Параметры помимо vm_id | Действие при destroy |
|---|---|---|
| casperlab_disk | size_gb задаёт полный размер дополнительного диска. Доступно только увеличение. | Удаляет диск и данные при allow_destroy = true |
| casperlab_system_disk | size_gb задаёт итоговый размер системного диска. Уменьшение невозможно. | Сохраняет диск |
| casperlab_ipv4 | Выделяет дополнительный адрес, возвращает address и id. | Освобождает адрес при allow_destroy = true |
| casperlab_ipv6 | Включает основной IPv6, возвращает address. Может потребоваться перезагрузка. | Сохраняет адрес |
| casperlab_ptr | ip_id и ptr. Используйте полное имя хоста в нижнем регистре без точки в конце или пустую строку для сброса. | Сохраняет PTR |
| casperlab_offsite | enabled управляет платной опцией. Примените false для отключения. | Сохраняет текущее состояние и начисления |
| casperlab_alerts | cpu, mem и disk в процентах от 50 до 100 либо 0, down и cooldown_hours от 1 до 72. | Сохраняет пороги |

Перед удалением диска или IPv4 отдельно примените allow_destroy = true. Включение этого флага разрешает и замену ресурса. Для разовых действий, включая восстановление копий и продление услуг, используйте CLI или SDK. После сетевого сбоя сверьте ресурсы в кабинете до повтора.

## Управление VPS в 0.5.0

В [примере](examples/vps-management/main.tf) Cloud-init заменяет сохранённый документ для следующей переустановки. Платный шаблон выключен по умолчанию. Проверьте terraform plan перед применением. Для записи требуется vps:write.

| Ресурс | Использование |
|---|---|
| casperlab_vps_clone | Платный клон. Передайте source_vm_id, product_id, billing_period, hostname и публичный ssh_keys. Регион наследуется. Для чтения новой услуги нужен services:read, для отмены services:write. ID ресурса соответствует новой услуге. |
| casperlab_image | vm_id и name. Создаёт платный шаблон. Для согласованности данных предварительно остановите машину. |
| casperlab_iso | name и публичный HTTPS url без секретов. Необязательный vm_id выбирает узел. Следите за status до готовности образа. |
| casperlab_user_data | vm_id и user_data. Передайте пустую строку для очистки. Terraform хранит текст в состоянии, даже когда скрывает его в плане. Не включайте пароли. |
| casperlab_speed | vm_id, mbps, monthly и charge из одного предложения vps_traffic. Изменённую цену провайдер отклонит. Для отключения выберите предложение с mbps = 0. |

Для уничтожения клона, шаблона или ISO отдельно примените allow_destroy = true. Удаление настроек скорости и Cloud-init из конфигурации сохраняет настройки и возможные начисления. Для переустановки, Rescue Mode, форматирования, сброса пароля или сети и консоли используйте SDK или CLI.

## Хостинг в 0.6.0

[Пример подключения Git и защиты почты](examples/hosting/main.tf). Для изменений нужен токен с правом `hosting:write`. Укажите `service_id` для всех ресурсов и `domain` для всех, кроме plan, addons, ssh, ssh_key и cron. Добавляйте префикс `casperlab_hosting_` к именам в таблице.

| Ресурс | Аргументы и результаты |
|---|---|
| `domain` | `domain` |
| `alias` | `alias` |
| `ssl`, `stats` | `enabled` |
| `git` | `repo_url`, `branch`, `composer` → `public_key` |
| `plan` | `product_id` |
| `addons` | `disk`, `sites`, `mailboxes`, `databases` |
| `php` | `template` |
| `php_settings` | `memory_limit_mb`, `upload_max_mb`, `max_execution_time`, `max_input_vars`, `display_errors` |
| `web` | `ssl_force`, `fastcgi_cache`, `template` |
| `redirect` | `redirect` (none/www/bare/url), `redirect_url` (url) |
| `ssh` | `console` |
| `mail_protection` | `antispam`, `antivirus` |
| `catchall` | `email` |
| `error_page` | `page` (404/50x), `content` |
| `staging` | `mode` (files/wordpress) → `status` |
| `ftp` | `username`, [`path`] |
| `http_auth` | `username` |
| `ssh_key` | `key` |
| `cron` | `min`, `hour`, `day`, `month`, `wday`, `command` |

Пароли для создания учётных записей и включения статистики задайте в окружении через `CASPERLAB_FTP_PASSWORD`, `CASPERLAB_HTTP_AUTH_PASSWORD` и `CASPERLAB_STATS_PASSWORD`. Для публичного ключа OpenSSH нужен уникальный комментарий из одного слова. У Cron должна быть уникальная комбинация команды и расписания. Команда сохраняется в состоянии Terraform, поэтому исключите из неё секреты.

Для удаления domain, alias, git, staging, ftp, http_auth, ssh_key или cron сначала отдельно примените `allow_destroy = true`. Для остальных ресурсов destroy только прекращает управление. Изменения тарифа и дополнений могут повлечь списания, которые продолжатся после удаления ресурса из состояния. Настройка Git не запускает деплой. Для разовых действий, включая деплой, восстановление и передачу файлов, используйте CLI или SDK.

## Домены и мониторинг в 0.7.0

[Пример конфигурации](examples/portal/main.tf). Для доменов укажите domain_id и право domains:write. Для мониторинга укажите service_id услуги мониторинга и право services:write.

Перед удалением привязки хостинга или переадресации отдельно примените allow_destroy = true. Почтовый ресурс заменяет весь список пересылок. Для остальных настроек destroy прекращает управление и сохраняет текущее значение. Приватность WHOIS может быть платной. Смена контакта может потребовать идентификации. Для внешнего DNS задайте enabled = true и records с ключами. Для отключения укажите enabled = false без records. Оплату, перенос домена и сообщения выполняйте отдельно в CLI.

```text
casperlab_domain_nameservers    nameservers
casperlab_domain_lock           locked
casperlab_domain_privacy        enabled
casperlab_domain_contact        domain_contact_id
casperlab_domain_dnssec         enabled, records
casperlab_domain_hosting        service_id
casperlab_domain_forward        target_url, code (301/302)
casperlab_domain_mail_forwards  aliases { alias, targets }
casperlab_service_monitor       url, interval_minutes, keyword, paused
```
