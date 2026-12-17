locals {
  databases = toset(["shop", "provider"])
}

resource "yandex_mdb_postgresql_cluster" "course" {
  name               = "course-postgres"
  environment        = "PRODUCTION"
  network_id         = yandex_vpc_network.course.id
  security_group_ids = [yandex_vpc_security_group.postgres.id]

  config {
    version = 16

    resources {
      resource_preset_id = "s2.micro"
      disk_type_id       = "network-ssd"
      disk_size          = 10
    }
  }

  host {
    zone             = var.zone
    subnet_id        = yandex_vpc_subnet.private.id
    assign_public_ip = false
  }
}

resource "yandex_mdb_postgresql_user" "app" {
  for_each = local.databases

  cluster_id = yandex_mdb_postgresql_cluster.course.id
  name       = each.key
  password   = var.database_passwords[each.key]
}

resource "yandex_mdb_postgresql_database" "app" {
  for_each = local.databases

  cluster_id = yandex_mdb_postgresql_cluster.course.id
  name       = each.key
  owner      = yandex_mdb_postgresql_user.app[each.key].name
}
