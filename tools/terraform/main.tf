# Applies a setup document to a patchbreech portal when the document changes.
#
#   module "patchbreech" {
#     source       = "github.com/SkYn3t-Lab/patchbreech//tools/terraform"
#     portal       = "https://portal.example"
#     api_key_file = "/etc/patchbreech/setup.key"
#     setup_file   = "${path.module}/fleet.json"
#   }
#
# It runs "patchbreech api apply-setup", so the program has to be on the
# machine Terraform runs on. Terraform sees that the file changed, and not
# that somebody changed the portal by hand: the same command with --dry-run
# says that. Taking the module out of a configuration leaves the portal as it is.

terraform {
  required_version = ">= 1.4.0"
}

variable "portal" {
  type        = string
  description = "The address of the portal."
}

variable "api_key_file" {
  type        = string
  description = "A file that holds an API key of the portal. The key itself is in no plan and no state."
}

variable "setup_file" {
  type        = string
  description = "The setup document, in the form \"patchbreech api export-setup\" gives."
}

variable "prune" {
  type        = bool
  description = "Delete what the document's sections do not name. Settings are never deleted."
  default     = false
}

variable "ca" {
  type        = string
  description = "File of a certificate authority to trust for the portal."
  default     = ""
}

variable "program" {
  type        = string
  description = "The patchbreech program."
  default     = "patchbreech"
}

resource "terraform_data" "setup" {
  triggers_replace = [var.portal, filesha256(var.setup_file), var.prune]

  # The program is started by itself and not by a shell, so nothing in a name
  # is read as a command.
  provisioner "local-exec" {
    interpreter = [var.program, "api", "apply-setup", "--prune=${var.prune}", "--setup"]
    command     = abspath(var.setup_file)
    environment = {
      PATCHBREECH_PORTAL       = var.portal
      PATCHBREECH_API_KEY_FILE = var.api_key_file
      PATCHBREECH_CA           = var.ca
    }
  }
}

output "setup" {
  description = "The SHA-256 of the document that was applied last."
  value       = filesha256(var.setup_file)
  depends_on  = [terraform_data.setup]
}
