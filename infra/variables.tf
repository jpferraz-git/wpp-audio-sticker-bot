variable "subscription_id" {
  description = "ID da Subscription Azure (`az account show --query id -o tsv`)."
  type        = string
}

variable "location" {
  description = "Região Azure (ex: brazilsouth, eastus)."
  type        = string
  default     = "brazilsouth"
}

variable "name_prefix" {
  description = "Prefixo para nomear os recursos."
  type        = string
  default     = "wpp-sticker-bot"
}

variable "vm_size" {
  description = "SKU da VM (Standard_B2s = 2 vCPU/4 GB ~US$0.04/h; Standard_B1s = Free Tier 1 vCPU/1 GB)."
  type        = string
  default     = "Standard_B2s"
}

variable "ssh_public_key_path" {
  description = "Caminho da chave SSH pública local."
  type        = string
  default     = "~/.ssh/id_ed25519.pub"
}

variable "ssh_allowed_cidr" {
  description = "CIDR autorizado para SSH (recomendado: SEU_IP/32)."
  type        = string
  default     = "*"
}

variable "repo_url" {
  description = "Repositório Git do bot."
  type        = string
  default     = "https://github.com/jpferraz-git/wpp-audio-sticker-bot.git"
}

variable "bot_phone_number" {
  description = "Número do bot (somente dígitos, ex: 5511999999999) para os links wa.me."
  type        = string
  default     = ""
}

variable "cloudflare_tunnel_token" {
  description = "Token do Cloudflare Tunnel (opcional; sem ele, acesse a Web UI via SSH port-forward)."
  type        = string
  default     = ""
  sensitive   = true
}
