output "public_ip" {
  description = "IP público da VM na Azure."
  value       = azurerm_public_ip.this.ip_address
}

output "ssh_command" {
  description = "Comando SSH para acessar a VM."
  value       = "ssh azureuser@${azurerm_public_ip.this.ip_address}"
}

output "qr_logs_command" {
  description = "Comando para ver o QR Code de pareamento do WhatsApp após o cloud-init concluir."
  value       = "ssh azureuser@${azurerm_public_ip.this.ip_address} 'sudo docker logs -f wpp-bot'"
}

output "web_ui_tunnel_command" {
  description = "Port-forward SSH para testar a Web UI em http://localhost:8080 sem precisar de Cloudflare Tunnel."
  value       = "ssh -N -L 8080:127.0.0.1:8080 azureuser@${azurerm_public_ip.this.ip_address}"
}
