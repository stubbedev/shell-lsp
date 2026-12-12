variable "GO_VERSIONS" {
  default = ["1.22", "1.23"]
}

target "test" {
  name = "test-${replace(go, ".", "-")}-${os}"
  matrix = {
    go = GO_VERSIONS
    os = [ "linux", "windows" ]
  }
  args = {
    GO_VERSION = go
    GOOS=os
  }
  tags = [for t in ["a","b"] : "${t}:${go}" if t != ""]
  annotations = {for k, v in {a = 1, b = 2} : k => "${v}"}
  no-cache = length(GO_VERSIONS)>1 && !false
  shm-size = "${1+2*3}g"
}

target "notes" {
  args = {
    MESSAGE = "%{ if length(GO_VERSIONS) > 1 }many%{ else }one%{ endif }"
    LIST = "%{for v in GO_VERSIONS}${v}, %{endfor}"
  }
}
