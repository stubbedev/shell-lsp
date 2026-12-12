# Builds the application images.
variable "TAG" {
    default = "latest"
}
variable "REGISTRY" {
  default="ghcr.io/example"
  description = "Where the images are pushed"
}
variable "PUSH" {
  default = false
}

function "image" {
  params = [name]
  result = "${REGISTRY}/${name}:${TAG}"
}

group "default" {
targets = ["app","worker"]
}

target "_common" {
  context = "."
  args = {
    GO_VERSION="1.23"
    NODE_VERSION = "22" # LTS
    BUILD_DATE   = timestamp()
  }
  labels = {
    "org.opencontainers.image.source" = "https://example.invalid/app"
    "org.opencontainers.image.licenses"="MIT"
  }
  cache-from = ["type=gha"]
  cache-to = [ "type=gha,mode=max" ]
}

target "app" {
  inherits = ["_common"]
  dockerfile = "app.Dockerfile"
  tags = [image("app"), "${REGISTRY}/app:edge"]
  platforms = ["linux/amd64", "linux/arm64"]
  output = PUSH ? ["type=registry"] : ["type=docker"]
  contexts = {
    base = "docker-image://alpine:3.20"
    src  = "../src"
  }
}

target "worker" {
  inherits = [ "_common" ]
  dockerfile = "worker.Dockerfile"
  tags = [image("worker")]
  args = {
    ENTRY = <<-EOT
      #!/bin/sh
      exec /usr/local/bin/worker "$@"
      EOT
  }
}

target "lint" { target = "lint" }
