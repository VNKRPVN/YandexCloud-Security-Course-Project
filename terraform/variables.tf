variable "zone" {
  description = "Зона размещения обеих ВМ и PostgreSQL."
  type        = string
  default     = "ru-central1-a"
}

variable "ssh_public_key_path" {
  description = "Путь к публичному ключу OpenSSH."
  type        = string
  default     = "~/.ssh/courseproject_yc.pub"
}

variable "ssh_source_cidr" {
  description = "IPv4-сеть, которой разрешён SSH на Shop."
  type        = string
  default     = "0.0.0.0/0"
}

variable "database_passwords" {
  description = "Пароли владельцев баз shop и provider, заданные вне репозитория."
  type        = object({ shop = string, provider = string })
  sensitive   = true
  nullable    = false

  validation {
    condition     = length(var.database_passwords.shop) >= 16 && length(var.database_passwords.provider) >= 16 && var.database_passwords.shop != var.database_passwords.provider
    error_message = "Задайте два разных пароля длиной от 16 символов."
  }
}

variable "shop_public_ip" {
  description = "Уже зарезервированный публичный IPv4 ВМ Shop."
  type        = string
  default     = "89.169.156.167"
}
