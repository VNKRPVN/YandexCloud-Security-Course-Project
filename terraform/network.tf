locals {
  shop_ip     = "10.42.10.10"
  provider_ip = "10.42.20.10"
  admin_user  = "ubuntu"
}

resource "yandex_vpc_network" "course" {
  name = "course-project"
}

resource "yandex_vpc_subnet" "shop" {
  name           = "course-shop"
  zone           = var.zone
  network_id     = yandex_vpc_network.course.id
  v4_cidr_blocks = ["10.42.10.0/24"]
}

resource "yandex_vpc_gateway" "nat" {
  name = "course-private-egress"

  shared_egress_gateway {}
}

resource "yandex_vpc_route_table" "private" {
  name       = "course-private"
  network_id = yandex_vpc_network.course.id

  static_route {
    destination_prefix = "0.0.0.0/0"
    gateway_id         = yandex_vpc_gateway.nat.id
  }
}

resource "yandex_vpc_subnet" "private" {
  name           = "course-private"
  zone           = var.zone
  network_id     = yandex_vpc_network.course.id
  route_table_id = yandex_vpc_route_table.private.id
  v4_cidr_blocks = ["10.42.20.0/24"]
}

resource "yandex_vpc_security_group" "shop" {
  name       = "course-shop"
  network_id = yandex_vpc_network.course.id

  ingress {
    description    = "SSH operator access"
    protocol       = "TCP"
    port           = 22
    v4_cidr_blocks = [var.ssh_source_cidr]
  }

  ingress {
    description    = "HTTP redirect and certificate validation"
    protocol       = "TCP"
    port           = 80
    v4_cidr_blocks = ["0.0.0.0/0"]
  }

  ingress {
    description    = "Public demo HTTPS"
    protocol       = "TCP"
    port           = 443
    v4_cidr_blocks = ["0.0.0.0/0"]
  }

  ingress {
    description    = "Provider webhook delivery"
    protocol       = "TCP"
    port           = 8080
    v4_cidr_blocks = ["${local.provider_ip}/32"]
  }

  egress {
    protocol       = "ANY"
    v4_cidr_blocks = ["0.0.0.0/0"]
  }
}

resource "yandex_vpc_security_group" "provider" {
  name       = "course-provider"
  network_id = yandex_vpc_network.course.id

  ingress {
    description    = "SSH via Shop"
    protocol       = "TCP"
    port           = 22
    v4_cidr_blocks = ["${local.shop_ip}/32"]
  }

  ingress {
    description    = "Shop and operator tunnel"
    protocol       = "TCP"
    port           = 8081
    v4_cidr_blocks = ["${local.shop_ip}/32"]
  }

  egress {
    protocol       = "ANY"
    v4_cidr_blocks = ["0.0.0.0/0"]
  }
}

resource "yandex_vpc_security_group" "postgres" {
  name       = "course-postgres"
  network_id = yandex_vpc_network.course.id

  ingress {
    description    = "Shop and Provider PostgreSQL clients"
    protocol       = "TCP"
    port           = 6432
    v4_cidr_blocks = ["${local.shop_ip}/32", "${local.provider_ip}/32"]
  }
}
