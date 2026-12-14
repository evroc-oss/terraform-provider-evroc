resource "evroc_lb_tls_route" "app" {
  name                = "app-route"
  hostnames           = ["app.example.com", "*.app.example.com"]
  backend_service_ref = evroc_lb_backend_service.app.fqid
}

resource "evroc_loadbalancer" "tls" {
  name = "tls-lb"

  listener {
    name       = "tls"
    protocol   = "TLS"
    port       = 443
    route_refs = [evroc_lb_tls_route.app.fqid]
  }
}
