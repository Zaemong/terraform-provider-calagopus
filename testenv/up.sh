#!/usr/bin/env bash
# Starts the throwaway panel, creates an admin user with two-factor
# authentication and an API key, and writes the provider's environment variables
# to testenv/.env for the acceptance tests:
#
#   testenv/up.sh
#   set -a; source testenv/.env; set +a
#   make testacc
set -euo pipefail

cd "$(dirname "$0")"
compose=(docker compose -f compose.yml)
url=http://127.0.0.1:18000

"${compose[@]}" up -d

echo "waiting for the panel at $url ..."
for _ in $(seq 1 60); do
  if curl -fsS -o /dev/null "$url/openapi.json"; then break; fi
  sleep 2
done
curl -fsS -o /dev/null "$url/openapi.json"

username=tfadmin
password=$(openssl rand -hex 16)

# This fails on a second run, when the user already exists.
if ! "${compose[@]}" exec -T web panel-rs users create \
    --username "$username" --email tfadmin@example.invalid \
    --name-first Terraform --name-last Admin \
    --password "$password" --admin true >/dev/null; then
  echo "could not create $username. To start from an empty panel, run:" >&2
  echo "  ${compose[*]} down -v" >&2
  exit 1
fi
"${compose[@]}" exec -T web panel-rs oobe finish >/dev/null || true

cookies=$(mktemp)
trap 'rm -f "$cookies"' EXIT

curl -fsS -c "$cookies" -H 'Content-Type: application/json' \
  -d "{\"user\":\"$username\",\"password\":\"$password\"}" \
  "$url/api/auth/login" >/dev/null

# A key can only put permissions it holds itself into a role ("more permissions
# than self"), so the key gets every server permission for the role tests.
server_permissions=$(curl -fsS -b "$cookies" "$url/api/client/permissions" |
  jq -c '[.server_permissions | to_entries[] | .key as $g | .value.permissions | keys[] | "\($g).\(.)"]')

# The key gets every admin permission, so each resource can be tested.
admin_permissions=$(curl -fsS -b "$cookies" "$url/api/client/permissions" |
  jq -c '[.admin_permissions | to_entries[] | .key as $g | .value.permissions | keys[] | "\($g).\(.)"]')

key=$(curl -fsS -b "$cookies" -H 'Content-Type: application/json' \
  -d "{\"name\":\"terraform-acc\",\"allowed_ips\":[],\"user_permissions\":[],\"server_permissions\":$server_permissions,\"admin_permissions\":$admin_permissions}" \
  "$url/api/client/account/api-keys" | jq -r .key)

# Two-factor authentication for the user, so the session login of
# calagopus_session_settings goes through the TOTP checkpoint.
totp_secret=$(curl -fsS -b "$cookies" "$url/api/client/account/two-factor" | jq -r .secret)
code=$(cd .. && go run ./testenv/totpcode "$totp_secret")
curl -fsS -b "$cookies" -H 'Content-Type: application/json' \
  -d "{\"code\":\"$code\",\"password\":\"$password\"}" \
  "$url/api/client/account/two-factor" >/dev/null

umask 077
cat > .env <<EOF
CALAGOPUS_URL=$url
CALAGOPUS_API_KEY=$key
CALAGOPUS_USERNAME=$username
CALAGOPUS_PASSWORD=$password
CALAGOPUS_TOTP_SECRET=$totp_secret
EOF
echo "wrote testenv/.env"
