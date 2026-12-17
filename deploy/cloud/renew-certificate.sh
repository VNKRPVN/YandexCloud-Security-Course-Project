#!/bin/sh
set -eu
cd /home/ubuntu/courseproject
docker run --rm \
  -v "$PWD/certs:/etc/letsencrypt" \
  -v "$PWD/acme:/var/www/acme" \
  certbot/certbot:v5.4.0 renew --quiet
docker compose --profile public exec -T nginx nginx -s reload

