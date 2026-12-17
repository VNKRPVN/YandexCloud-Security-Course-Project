output "shop_public_ip" {
  value = yandex_compute_instance.app["shop"].network_interface[0].nat_ip_address
}

output "vm_private_ips" {
  value = { for name, vm in yandex_compute_instance.app : name => vm.network_interface[0].ip_address }
}

output "postgres_host" {
  value = yandex_mdb_postgresql_cluster.course.host[0].fqdn
}
