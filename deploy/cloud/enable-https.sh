#!/bin/sh
set -eu

cd /home/ubuntu/courseproject
docker run --rm \
  -v "$PWD/certs:/etc/letsencrypt" \
  -v "$PWD/acme:/var/www/acme" \
  certbot/certbot:v5.4.0 certonly --webroot -w /var/www/acme \
  --preferred-profile shortlived --ip-address 89.169.156.167 \
  --agree-tos --register-unsafely-without-email --non-interactive --keep-until-expiring
install -m 0644 nginx-https.conf nginx/site-https.conf
docker compose --profile public exec -T nginx nginx -t
docker compose --profile public exec -T nginx nginx -s reload
install -m 0644 courseproject-cert-renew.service courseproject-cert-renew.timer /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now courseproject-cert-renew.timer
systemctl list-timers courseproject-cert-renew.timer --no-pager

