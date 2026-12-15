# Infraestrutura (Azure + Docker)

Provisiona 1 VM Ubuntu 24.04 na Azure (`Standard_B2s` por padrão — ~US$ 0.04/h, ideal para subir, testar e derrubar; ou `Standard_B1s` no Free Tier), VNet/NSG com apenas SSH exposto, container `wpp-bot` em `127.0.0.1:8080` e `cloudflared` opcional.

## Pré-requisitos
1. Azure CLI instalada e logada:
   ```bash
   az login
   az account show --query id -o tsv   # copie o subscription_id
   ```
2. `terraform` >= 1.6 instalado.

## Subir
```bash
cd infra
cp terraform.tfvars.example terraform.tfvars
# preencha subscription_id, ssh_allowed_cidr e bot_phone_number

terraform init
terraform apply
```

## Testar (QR Code + Web UI)
Aguarde ~2–3 min após o `apply` (build do Docker via `cloud-init`):
```bash
# Ver o QR Code do WhatsApp no terminal
$(terraform output -raw qr_logs_command)

# Abrir a Web UI em http://localhost:8080 sem precisar configurar Cloudflare Tunnel
$(terraform output -raw web_ui_tunnel_command)
```

## Derrubar tudo (zero custo restante)
```bash
terraform destroy
```
