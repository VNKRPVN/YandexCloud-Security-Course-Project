# Terraform для стенда в Yandex Cloud

Terraform управляет сетью, ВМ и Managed PostgreSQL. Порядок фактического развёртывания приложения, миграции, настройка HTTPS и проверки собраны в [руководстве по деплою](../docs/deployment.md).

## Ресурсы

| Ресурс | Конфигурация |
| --- | --- |
| VPC и подсети | Одна VPC, две подсети в `ru-central1-a`: `10.42.10.0/24` для Shop и `10.42.20.0/24` для Provider и PostgreSQL |
| Исходящий доступ | Один общий NAT-шлюз и таблица маршрутов приватной подсети с маршрутом `0.0.0.0/0` через него |
| Две ВМ | Ubuntu 24.04, `standard-v3`, по 2 vCPU, 4 ГБ RAM и загрузочному HDD на 25 ГБ |
| Группы безопасности | По одной для Shop, Provider и PostgreSQL |
| Managed PostgreSQL | PostgreSQL 16, один приватный хост в `ru-central1-a`, `s2.micro`, сетевой SSD на 10 ГБ |
| Базы и пользователи | `shop` и `provider`, у каждой базы отдельный владелец |

Статический публичный IPv4 Shop закреплён в Yandex Cloud. Terraform использует его через `shop_public_ip`. Provider и PostgreSQL доступны по приватной сети. По согласованной конфигурации SSH на Shop допускается с любого IPv4 и требует ключ. Переменная `ssh_source_cidr` задаёт разрешённую сеть.

## Подготовка доступа и переменных

- Terraform версии `>= 1.8, < 2.0` и провайдер Yandex Cloud из [файла версий](versions.tf).
- Сервисный аккаунт с доступом к ресурсам Compute, VPC и Managed PostgreSQL в каталоге проекта. Файл авторизованного ключа находится по пути `~/.config/courseproject/authorized_key.json`.
- Публичный ключ SSH по умолчанию берётся из `~/.ssh/courseproject_yc.pub`. Путь можно переопределить через `ssh_public_key_path`.
- Файл `~/.config/courseproject/database.tfvars.json` с двумя разными паролями от 16 символов. Для существующего стенда используйте тот же файл, с которым создавали роли PostgreSQL. Формат показан в [описании переменной](variables.tf).

Файлы ключей и переменных хранятся вне репозитория. Локальные `terraform.tfstate` и сохранённые планы также могут содержать секреты. Каталог `terraform/` исключает их из Git через [файл исключений](.gitignore).

## Проверка и применение плана

Из корня проекта в WSL:

```sh
umask 077
unset YC_TOKEN
export YC_CLOUD_ID=b1ghc438vmrpghsfm1go
export YC_FOLDER_ID=b1gh1n7d44tnko55k8p3
export YC_SERVICE_ACCOUNT_KEY_FILE="$HOME/.config/courseproject/authorized_key.json"

terraform -chdir=terraform init
terraform -chdir=terraform fmt -check
terraform -chdir=terraform validate
terraform -chdir=terraform plan \
  -var-file="$HOME/.config/courseproject/database.tfvars.json" \
  -out=courseproject-reviewed.tfplan
terraform -chdir=terraform show courseproject-reviewed.tfplan
```

Оператор применяет просмотренный план, если его изменения соответствуют текущей задаче. Для уже развёрнутого стенда без изменений ожидается пустой план. После частичного `apply` сформируйте свежий план на основе актуального состояния. Так мы продолжили после превышения квоты VPC и сохранили уже созданный NAT-шлюз.

```sh
terraform -chdir=terraform apply courseproject-reviewed.tfplan
terraform -chdir=terraform output -raw shop_public_ip
terraform -chdir=terraform output -raw postgres_host
terraform -chdir=terraform output -json vm_private_ips
```

## Приложение и панель

[Shop и Provider](https://89.169.156.167/) и [анализ журнала](https://89.169.156.167/analysis.html) доступны через Nginx на Shop. Для публикации оператор применил отдельный план `courseproject-https.tfplan`, который открыл TCP 80 и 443 в сетевой группе Shop. Результат составил `0 added, 1 changed, 0 destroyed`.

Шаги от сборки Linux-бинарников до проверки HTTPS в [руководстве по деплою](../docs/deployment.md) опираются на [облачный Compose](../deploy/cloud/compose.yaml) и [настройки публикации](../deploy/cloud/enable-https.sh).

