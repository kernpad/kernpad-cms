# Docker HA TLS certificates

Place `fullchain.pem` and `privkey.pem` here when using
`deploy/Caddyfile.ha-tls` (set `KERNPAD_HA_CADDYFILE` to that file and
`KERNPAD_HA_CERT_DIR` to this directory, or mount your own certificate
directory at `/certs`). Set `KERNPAD_HA_DOMAIN` in `.env`; the certificate
must cover that hostname. The Compose file passes `KERNPAD_HA_DOMAIN` into
the Caddy container.
