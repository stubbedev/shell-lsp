// A generic HCL configuration.
service "web" "primary" {
  port=8080
  hosts = [
    "a.example.invalid",
  "b.example.invalid",
  ]
  limits {
    cpu = 0.5
    memory_mb = 512   # soft limit
  }

  /* health checks */
  check "http" {
    path     = "/healthz"
    interval = "10s"
    retries = -3 + 6
  }
  env = merge(local.base_env, {
    MODE = "production"
  })
  selected = var.services[*].name
  first = var.services.0.name
}

provisioner "shell" {
  inline = [
    "apt-get update",
    "apt-get install -y curl",
  ]
}
