variable "project_id" {
  description = "GCP project ID"
  type        = string
}

variable "database_name" {
  description = "Firestore database name"
  type        = string
  default     = "aggregation-repro"
}

variable "location" {
  description = "Firestore database location"
  type        = string
  default     = "europe-west4"
}

provider "google" {
  project = var.project_id
}

resource "google_firestore_database" "repro" {
  project     = var.project_id
  name        = var.database_name
  location_id = var.location
  type        = "FIRESTORE_NATIVE"

  delete_protection_state = "DELETE_PROTECTION_DISABLED"
}

output "database_name" {
  value = google_firestore_database.repro.name
}
