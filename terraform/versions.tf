terraform {
  required_version = ">= 1.8, < 2.0"

  required_providers {
    yandex = {
      source  = "yandex-cloud/yandex"
      version = ">= 0.130, < 1.0"
    }
  }
}

provider "yandex" {
  zone = var.zone
}
