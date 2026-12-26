#!/bin/sh
set -euC
umask 077
if test -e .env; then echo ".env already exists" >&2; exit 1; fi
sed -e "s/^DB_PASSWORD=$/DB_PASSWORD=$(openssl rand -hex 24)/" \
    -e "s/^RUNTIME_PASSWORD=$/RUNTIME_PASSWORD=$(openssl rand -hex 24)/" \
    -e "s/^ADMIN_PASSWORD=$/ADMIN_PASSWORD=$(openssl rand -hex 24)/" \
    -e "s/^MASTER_KEY_1=$/MASTER_KEY_1=$(openssl rand -hex 32)/" .env.example >.env
