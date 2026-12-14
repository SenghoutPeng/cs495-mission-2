#!/usr/bin/env bash
set -euo pipefail
# Idempotent PostgreSQL provisioning for Ubuntu LTS (Server 3 or colocated API+DB)

: "${DB_NAME:=vaultsync}"
: "${DB_USER:=vaultsync}"
: "${DB_PASSWORD:?DB_PASSWORD must be set}"
: "${PG_LISTEN_ADDRESS:=127.0.0.1}"
: "${API_SERVER_IP:=127.0.0.1}"

apt-get update -y
DEBIAN_FRONTEND=noninteractive apt-get install -y postgresql postgresql-contrib

systemctl enable --now postgresql

sudo -u postgres psql -v ON_ERROR_STOP=1 <<SQL
DO \$\$
BEGIN
  IF NOT EXISTS (SELECT 1 FROM pg_roles WHERE rolname = '${DB_USER}') THEN
    CREATE ROLE ${DB_USER} WITH LOGIN PASSWORD '${DB_PASSWORD}';
  ELSE
    ALTER ROLE ${DB_USER} WITH PASSWORD '${DB_PASSWORD}';
  END IF;
END
\$\$;
SQL

if ! sudo -u postgres psql -tAc "SELECT 1 FROM pg_database WHERE datname='${DB_NAME}'" | grep -q 1; then
  sudo -u postgres createdb -O "${DB_USER}" "${DB_NAME}"
fi

PG_CONF=$(sudo -u postgres psql -tAc "SHOW config_file")
PG_HBA=$(sudo -u postgres psql -tAc "SHOW hba_file")

if [ "${PG_LISTEN_ADDRESS}" != "127.0.0.1" ]; then
  sed -i "s/^#*listen_addresses.*/listen_addresses = 'localhost,${PG_LISTEN_ADDRESS}'/" "${PG_CONF}"
  HBA_RULE="host ${DB_NAME} ${DB_USER} ${API_SERVER_IP}/32 scram-sha-256"
  if ! grep -Fq "${HBA_RULE}" "${PG_HBA}"; then
    echo "${HBA_RULE}" >> "${PG_HBA}"
  fi
fi

systemctl restart postgresql
echo "PostgreSQL provisioned successfully for database '${DB_NAME}'."

