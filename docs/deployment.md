# Развёртывание стенда в Yandex Cloud

Стенд развёрнут на двух ВМ в зоне `ru-central1-a`. Посетители открывают [панель сценариев](https://89.169.156.167/) или [анализ журнала](https://89.169.156.167/analysis.html) без логина и пароля.

## Архитектура развёртывания

| Компонент | Место запуска | Адрес |
| --- | --- | --- |
| Nginx | ВМ `course-shop` | Статический IPv4 `89.169.156.167`, входящие TCP 80 и 443 |
| Демопанель | ВМ `course-shop` | `127.0.0.1:8090` |
| Shop | ВМ `course-shop` | `10.42.10.10:8080` |
| Provider | ВМ `course-provider` | `10.42.20.10:8081` |
| Managed PostgreSQL 16 | Один хост в приватной подсети | `rc1a-l534r7chas8u4h75.mdb.yandexcloud.net:6432`, базы `shop` и `provider` |

```mermaid
flowchart LR
    Browser["Браузер"] -->|"HTTPS · 443"| Nginx
    subgraph ShopVM["ВМ Shop"]
        Nginx -->|"HTTP · loopback · 8090"| Panel["Демопанель Go"]
        Panel --> Shop["Shop"]
    end
    subgraph ProviderVM["ВМ Provider"]
        Provider["Provider"]
    end
    Panel -->|"Учебные команды · 8081"| Provider
    Shop -->|"Регистрация · 8081"| Provider
    Provider -->|"Webhook · 8080"| Shop
    Shop -->|"TLS · 6432"| DB[("Managed PostgreSQL")]
    Provider -->|"TLS · 6432"| DB
    Panel -->|"HTTPS · анализ"| Alice["Alice AI LLM"]
```

Браузер обращается только к Nginx. Внутренние HTTP-запросы выполняет Go-панель. Поэтому кнопки подтверждения и доставки работают с Provider на отдельной ВМ. Shop и Provider общаются по приватной сети. Подпись HMAC по-прежнему проверяет Shop, включая запросы из учебных сценариев. Панель открывает посетителям общие учебные данные и ограниченную выборку аудита. Токены остаются в серверных файлах окружения. Nginx ограничивает запросы на IP клиента и суммарную частоту вызовов Alice.

## 1. Инфраструктура через Terraform

У Terraform был отдельный сервисный аккаунт Yandex Cloud с правами на ресурсы Compute, VPC и Managed PostgreSQL в каталоге проекта. Для входа использовался авторизованный JSON-ключ из домашнего каталога WSL. SSH использует отдельную пару Ed25519. В метаданные ВМ попадает публичный SSH-ключ. Закрытый ключ остаётся на машине оператора.

Подробные команды `init`, `plan` и `apply`, входные переменные и перечень ресурсов приведены в [инструкции Terraform](../terraform/README.md).

Фактический порядок создания инфраструктуры был таким.

1. Первый `apply` создал NAT-шлюз. Создание VPC остановилось по квоте `vpc.networks.count`.
2. После увеличения квоты оператор сформировал свежий план. Terraform уже учитывал NAT-шлюз в состоянии. Следующий `apply` добавил 14 ресурсов.
3. За Shop закрепили статический IP. Текущая конфигурация ВМ ссылается на этот адрес через `shop_public_ip`.
4. После запуска приложения отдельный план `courseproject-https.tfplan` добавил входящие TCP 80 и 443 в группу Shop. Оператор применил изменение, результат составил `0 added, 1 changed, 0 destroyed`.

[Cloud-init](../terraform/cloud-init.yaml.tftpl) создал пользователя `ubuntu`, добавил публичный ключ и установил Docker и Compose. Shop доступен по SSH через публичный IP. Provider доступен через SSH-переход с Shop. Для приложений открыты TCP 8080 на Shop только с адреса Provider и TCP 8081 на Provider только с адреса Shop. TCP 6432 БД разрешён с обеих ВМ. Для исходящего доступа Provider использует NAT-шлюз.

### SSH из WSL

В файле `~/.ssh/courseproject.conf` можно задать те же псевдонимы, которые использовались при деплое.

```sshconfig
Host course-shop
    HostName 89.169.156.167
Host course-provider
    HostName 10.42.20.10
    ProxyJump course-shop
Host course-shop course-provider
    User ubuntu
    IdentityFile ~/.ssh/courseproject_yc
    IdentitiesOnly yes
```

```sh
export COURSE_SSH_CONFIG="$HOME/.ssh/courseproject.conf"
ssh -F "$COURSE_SSH_CONFIG" course-shop 'hostname; sudo docker compose version'
ssh -F "$COURSE_SSH_CONFIG" course-provider 'hostname; sudo docker compose version'
```

## 2. Сборка и передача приложения

Бинарники собрали из корня проекта в WSL под Linux x86-64. Интерфейс встроен в бинарник демопанели, поэтому отдельный сервер сборки фронтенда на ВМ не понадобился.

```sh
mkdir -p .demo/cloud/shop .demo/cloud/provider
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o .demo/cloud/shop/app ./cmd/shop
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o .demo/cloud/provider/app ./cmd/provider
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -o .demo/cloud/shop/demo ./cmd/demo
curl -fsS https://storage.yandexcloud.net/cloud-certs/CA.pem -o .demo/cloud/cloud-ca.pem
chmod 0644 .demo/cloud/cloud-ca.pem
chmod 0755 .demo/cloud/shop/app .demo/cloud/provider/app .demo/cloud/shop/demo
```

На обе ВМ скопировали [облачный Compose](../deploy/cloud/compose.yaml), CA PostgreSQL, бинарник соответствующего приложения и его SQL-миграцию. На Shop дополнительно скопировали бинарник `demo`, конфигурации Nginx, скрипты Certbot и файлы systemd. Каталог развёртывания на каждой ВМ — `/home/ubuntu/courseproject`.

```sh
for role in shop provider; do
  ssh -F "$COURSE_SSH_CONFIG" "course-$role" 'umask 077; mkdir -p ~/courseproject'
  scp -F "$COURSE_SSH_CONFIG" \
    ".demo/cloud/$role/app" .demo/cloud/cloud-ca.pem deploy/cloud/compose.yaml \
    "migrations/$role/001_init.sql" "course-$role:courseproject/"
done

scp -F "$COURSE_SSH_CONFIG" .demo/cloud/shop/demo \
  deploy/cloud/nginx-http.conf deploy/cloud/nginx-https.conf \
  deploy/cloud/enable-https.sh deploy/cloud/renew-certificate.sh \
  deploy/cloud/courseproject-cert-renew.service deploy/cloud/courseproject-cert-renew.timer \
  course-shop:courseproject/
```

### Окружение приложений

Секреты подготовили в WSL и передали по SSH в отдельные файлы с правами `0600`. Пароли БД взяли из тех же переменных, с которыми применяли Terraform. Ключ HMAC и токены облачного стенда сгенерировали отдельно от локальной среды. При обновлении бинарников используются прежние файлы окружения.

| Файл | Настройки |
| --- | --- |
| `app.env` на обеих ВМ | `POSTGRES_HOST` — DNS-имя из `terraform output -raw postgres_host`, `POSTGRES_PORT=6432`, `POSTGRES_SSLMODE=verify-full`, `POSTGRES_SSLROOTCERT=/opt/course/cloud-ca.pem`, `OUTBOUND_HTTP_TIMEOUT=3s`, `LOG_LEVEL=info`, `DEMO_TRACE_ENABLED=1`, общие `WEBHOOK_HMAC_KEY_HEX` и `PROVIDER_REGISTRATION_TOKEN` |
| `app.env` на Shop, дополнительно | `SHOP_HTTP_ADDR=10.42.10.10:8080`, `SHOP_DB_NAME=shop`, `SHOP_DB_USER=shop`, `SHOP_DB_PASSWORD`, `PROVIDER_BASE_URL=http://10.42.20.10:8081`, `SHOP_ORDERS_TOKEN`, `SHOP_AUDIT_TOKEN` |
| `app.env` на Provider, дополнительно | `PROVIDER_HTTP_ADDR=10.42.20.10:8081`, `PROVIDER_DB_NAME=provider`, `PROVIDER_DB_USER=provider`, `PROVIDER_DB_PASSWORD`, `SHOP_WEBHOOK_URL=http://10.42.10.10:8080/v1/webhooks/payments`, `PROVIDER_OPERATOR_TOKEN` |
| `panel.env` на Shop | `DEMO_PORT=8090`, `SHOP_HOST=10.42.10.10`, `PROVIDER_HOST=10.42.20.10`, `DEMO_TRACE_ENABLED=1`, тот же ключ HMAC для учебных образцов, токены заказов, аудита и оператора Provider, `YANDEX_FOLDER_ID` и `YANDEX_API_KEY` для Alice |

`WEBHOOK_HMAC_KEY_HEX` содержит 32 случайных байта в шестнадцатеричном виде. Четыре токена имеют отдельные значения. Для копирования заранее подготовленного `app.env` можно передать его через stdin, не выводя значения в терминал.

```sh
ssh -F "$COURSE_SSH_CONFIG" course-shop \
  'umask 077; cat > ~/courseproject/app.env && chmod 0600 ~/courseproject/app.env' \
  < .demo/cloud/shop/app.env
```

Тем же способом на Provider отправляется его `app.env`, а на Shop отправляется `panel.env`. Ключ Alice используется только сервером панели. Секреты Terraform, SSH, webhook и AI имеют разные назначения и хранятся отдельно.

## 3. Миграции Managed PostgreSQL

Terraform создал пустые базы и их владельцев. Перед первым запуском сервиса на каждой ВМ выполнили свою `001_init.sql` через временный контейнер `postgres:16-alpine` с клиентом `psql`. На Shop появились таблицы `orders`, `payment_attempts`, `processed_webhook_events` и `webhook_audit`. На Provider появилась таблица `payments`.

Для повтора первичной установки на ВМ подготовьте временный файл `migration.env` с правами `0600`. Формат Docker `--env-file` — `KEY=value`, без обрамляющих кавычек. Укажите `PGHOST` с DNS-именем кластера, `PGPORT=6432`, `PGSSLMODE=verify-full`, `PGSSLROOTCERT=/opt/course/cloud-ca.pem`, `PGDATABASE`, `PGUSER` и `PGPASSWORD` роли этой ВМ.

```sh
cd ~/courseproject
psql_cloud() {
  sudo docker run --rm --network host --env-file migration.env \
    -v "$PWD/cloud-ca.pem:/opt/course/cloud-ca.pem:ro" \
    -v "$PWD/001_init.sql:/opt/course/001_init.sql:ro" \
    --entrypoint psql postgres:16-alpine -X -v ON_ERROR_STOP=1 "$@"
}

psql_cloud -c '\conninfo'
psql_cloud -Atc "SELECT tablename FROM pg_tables WHERE schemaname = 'public'"
# Выполнить один раз на пустой базе.
psql_cloud --single-transaction -f /opt/course/001_init.sql
rm -f migration.env
```

В штатном обновлении приложения первичная миграция пропускается при наличии схемы. `verify-full` проверяет сертификат сервера и его соответствие имени кластера. Для обеих баз команда `\conninfo` подтвердила TLS 1.3 на клиентских соединениях.

## 4. Запуск контейнеров

На обеих ВМ запустили `app`. На Shop дополнительно запустили профиль `panel`.

```sh
cd ~/courseproject
sudo docker compose up -d app
# Только на Shop.
sudo install -d -m 0700 -o 65534 -g 65534 data
sudo docker compose --profile panel up -d panel
```

Облачный Compose явно задаёт `DEMO_SHOW_HMAC_TAGS=1` для приложения и `DEMO_SHOW_ORDER_KEY=1` для панели. Это позволяет сравнить полные теги и увидеть UUID ключа идемпотентности на общем учебном стенде. Секрет HMAC и токены остаются в серверной конфигурации.

Контейнеры Go используют сеть хоста, поэтому адрес прослушивания задаётся приложением. Бинарники смонтированы только для чтения и выполняются от UID/GID 65534. История запусков Alice пишется в `data/.demo/analysis.jsonl` на Shop. Данные заказов, платежей и журнал решений Shop остаются в PostgreSQL при пересоздании контейнеров.

До открытия публичных портов проверили оба `GET /healthz` и открыли панель через локальный SSH-туннель. Проверка `healthz` включает запрос к БД.

```sh
ssh -F "$COURSE_SSH_CONFIG" course-shop \
  'curl -fsS http://10.42.10.10:8080/healthz && curl -fsS http://10.42.20.10:8081/healthz'
ssh -F "$COURSE_SSH_CONFIG" -N -L 18090:127.0.0.1:8090 course-shop
```

Локальный адрес туннеля — [http://127.0.0.1:18090/](http://127.0.0.1:18090/).

## 5. Публичный HTTPS и продление сертификата

На Shop сначала запустили Nginx с HTTP-конфигурацией. Она оставляет каталог `/.well-known/acme-challenge/` доступным для проверки Let’s Encrypt, а остальные HTTP-запросы перенаправляет на HTTPS.

```sh
cd ~/courseproject
install -d -m 0755 nginx acme acme/.well-known acme/.well-known/acme-challenge
sudo install -d -m 0700 certs
install -m 0644 nginx-http.conf nginx/site-http.conf
sudo docker compose --profile public up -d nginx
```

После применения плана для TCP 80 и 443 проверили снаружи доступность временного файла в каталоге ACME. Затем на Shop выполнили:

```sh
sudo /bin/sh /home/ubuntu/courseproject/enable-https.sh
```

[Скрипт](../deploy/cloud/enable-https.sh) запрашивает у Let’s Encrypt короткоживущий сертификат на IPv4 через Certbot и HTTP-01. Ключ и цепочка хранятся в каталоге `certs` на Shop. Скрипт добавляет HTTPS-конфигурацию, выполняет `nginx -t`, перечитывает настройки и включает `courseproject-cert-renew.timer`. Nginx передаёт запросы на `127.0.0.1:8090` и сопоставляет Origin публичной панели с локальным адресом Go-сервера.

Таймер проверяет необходимость продления дважды в сутки. После успешного запуска Certbot сервис перечитывает конфигурацию Nginx. Для продления нужны сохранённые файлы Certbot и доступный извне TCP 80. Пробное продление подтвердили через тестовый сервер ACME:

```sh
cd ~/courseproject
systemctl list-timers courseproject-cert-renew.timer
sudo docker run --rm \
  -v "$PWD/certs:/etc/letsencrypt" -v "$PWD/acme:/var/www/acme" \
  certbot/certbot:v5.4.0 renew --dry-run --non-interactive --no-random-sleep-on-renew
```

## 6. Приёмка и сопровождение

```sh
curl -fsSI http://89.169.156.167/
curl -fsSI https://89.169.156.167/
openssl s_client -connect 89.169.156.167:443 \
  -verify_ip 89.169.156.167 -verify_return_error -brief </dev/null
```

HTTP вернул `301` с HTTPS-адресом, HTTPS вернул `200`, OpenSSL подтвердил сертификат для указанного IP. В Chrome напрямую по HTTPS проверили все пять сценариев кнопками и ручными командами, карточки журнала обмена, статусы заказов и записи отказов. Alice вернула объяснение с тремя проверенными ссылками на аудит. Подробности есть в [результатах облачного прогона](test-plan.md#облачный-прогон).

Для диагностики на Shop используйте `sudo docker compose --profile panel --profile public ps` и `sudo docker compose --profile panel --profile public logs --tail=50 app panel nginx`. На Provider достаточно `sudo docker compose ps` и `sudo docker compose logs --tail=50 app`.

При обновлении Go-кода соберите нужный бинарник, передайте его под временным именем и замените файл на ВМ. Затем пересоздайте соответствующий контейнер, чтобы Compose заново смонтировал файл. Для `app` команда `sudo docker compose up -d --force-recreate app`, для панели — `sudo docker compose --profile panel up -d --force-recreate panel`. Смена бинарника и обычное продление сертификата выполняются на ВМ. Terraform применяется при изменении ресурсов облака или сетевых правил.
