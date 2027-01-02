#!/bin/sh
# Generate local-only credentials. Never reset an existing database password.
set -eu
umask 077
mkdir -p .local
chmod 700 .local
if [ ! -f .local/compose.env ]; then
  {
    for name in MYSQL_ROOT_PASSWORD MYSQL_PASSWORD KNOWFLOW_OBJECT_ACCESS KNOWFLOW_OBJECT_SECRET KNOWFLOW_ADMIN_TOKEN GRAFANA_PASSWORD CDC_PASSWORD; do
      printf '%s=%s\n' "$name" "$(openssl rand -hex 16)"
    done
  } > .local/compose.env
fi
if [ ! -f .local/jwt.pem ]; then openssl genrsa -out .local/jwt.pem 2048; fi
if [ ! -f .local/localhost.crt ]; then
  openssl req -x509 -nodes -newkey rsa:2048 -days 30 -subj /CN=localhost -addext 'subjectAltName=DNS:localhost,IP:127.0.0.1' -keyout .local/localhost.key -out .local/localhost.crt
fi
if [ ! -f .local/monitor_token ]; then sed -n 's/^KNOWFLOW_ADMIN_TOKEN=//p' .local/compose.env > .local/monitor_token; fi
# Bind mounts use the file mode on the host. The enclosing directory is private.
chmod 444 .local/jwt.pem .local/localhost.key .local/localhost.crt .local/monitor_token
