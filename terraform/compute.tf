data "yandex_compute_image" "ubuntu" {
  family    = "ubuntu-2404-lts"
  folder_id = "standard-images"
}

locals {
  servers = {
    shop = {
      ip        = local.shop_ip
      subnet_id = yandex_vpc_subnet.shop.id
      group_id  = yandex_vpc_security_group.shop.id
      public_ip = true
    }
    provider = {
      ip        = local.provider_ip
      subnet_id = yandex_vpc_subnet.private.id
      group_id  = yandex_vpc_security_group.provider.id
      public_ip = false
    }
  }

  cloud_init = templatefile("${path.module}/cloud-init.yaml.tftpl", {
    username = local.admin_user
    ssh_key  = trimspace(file(pathexpand(var.ssh_public_key_path)))
  })
}

resource "yandex_compute_instance" "app" {
  for_each = local.servers

  name        = "course-${each.key}"
  hostname    = "course-${each.key}"
  zone        = var.zone
  platform_id = "standard-v3"

  resources {
    cores  = 2
    memory = 4
  }

  boot_disk {
    initialize_params {
      image_id = data.yandex_compute_image.ubuntu.id
      size     = 25
      type     = "network-hdd"
    }
  }

  network_interface {
    subnet_id          = each.value.subnet_id
    ip_address         = each.value.ip
    nat                = each.value.public_ip
    nat_ip_address     = each.key == "shop" ? var.shop_public_ip : null
    security_group_ids = [each.value.group_id]
  }

  metadata = {
    user-data = local.cloud_init
  }
}
