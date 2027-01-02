package files

import "slices"

var (
	Compose = []string{"compose.yaml", "compose.yml", "docker-compose.yml", "docker-compose.yaml"}
	JSON    = []string{"docker-bake.json", "docker-bake.override.json"}
	HCL     = []string{"docker-bake.hcl", "docker-bake.override.hcl"}
	Default = slices.Concat(Compose, JSON, HCL)
)
