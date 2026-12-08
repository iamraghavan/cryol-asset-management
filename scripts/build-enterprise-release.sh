#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
platform=${1:-linux-x64}
case "$platform" in linux-x64) arch=amd64 ;; linux-arm64) arch=arm64 ;; *) echo 'Expected linux-x64 or linux-arm64' >&2; exit 2 ;; esac
version=$(tr -d '\r\n' < VERSION)
artifact="$PWD/dist/Cryol-$version-$platform-enterprise"
if [[ -e "$artifact" ]]; then echo 'Use a clean release output directory.' >&2; exit 2; fi
payload="$artifact/payload"
mkdir -p "$payload/bin" "$payload/images" "$payload/install" "$artifact/engine"
command -v docker >/dev/null
command -v dotnet >/dev/null
command -v node >/dev/null
[[ $(docker info --format '{{.OSType}}') == linux ]]
[[ $(docker info --format '{{.Architecture}}') == "$arch" || $(docker info --format '{{.Architecture}}') == x86_64 && "$arch" == amd64 ]]
if [[ ! -f .cryol-local/release-signing-private.pem ]]; then
 echo 'Prepare the release signing key and matching embedded public key before building.' >&2; exit 2
fi
docker build --build-arg "CRYOL_VERSION=$version" -t "cryol-app-build:$version" .
docker build -f apps/worker/Dockerfile -t "cryol-worker-build:$version" .
images=("cryol-app-build:$version" "cryol-worker-build:$version" postgres:18-alpine valkey/valkey:8-alpine rabbitmq:4-management-alpine opensearchproject/opensearch:3 quay.io/keycloak/keycloak:26.8.2 nginx:1-alpine)
names=(APP WORKER POSTGRES VALKEY RABBITMQ OPENSEARCH KEYCLOAK NGINX)
ids=()
for i in "${!images[@]}"; do
 if (( i >= 2 )); then docker pull "${images[$i]}"; fi
 id=$(docker image inspect --format '{{.Id}}' "${images[$i]}")
 [[ "$id" =~ ^sha256:[0-9a-f]{64}$ ]]
 printf 'CRYOL_%s_IMAGE=%s\n' "${names[$i]}" "$id" >> "$payload/images/images.env"
 ids+=("$id")
done
docker save -o "$payload/images/services.tar" "${ids[@]}"
(cd apps/server; CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -ldflags "-X main.version=$version" -o "$payload/bin/cryol-server" ./cmd/cryol-server; CGO_ENABLED=0 GOOS=linux GOARCH="$arch" go build -trimpath -o "$payload/bin/cryol-cli" ./cmd/cryol-cli)
dotnet publish installer/cli/CryolSetup.Cli.csproj -c Release -r "$platform" --self-contained true -o "$artifact/engine"
cp -R deploy "$payload/"
cp installer/platform/* "$payload/install/"
cp LICENSES.md installer/EULA.txt "$artifact/"
node scripts/sign-release.cjs "$payload" "$platform" client,server,postgres,keycloak,valkey,rabbitmq,worker,opensearch,nginx
tar -C "$artifact" -czf "$PWD/dist/CryolSetup-$version-$platform-enterprise.tar.gz" .
sha256sum "dist/CryolSetup-$version-$platform-enterprise.tar.gz"
