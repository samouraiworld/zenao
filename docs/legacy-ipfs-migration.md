# Legacy IPFS (Kubo & Pinata) Migration Runbook

> Production uploads now run on **Kura** (`ZENAO_FILE_STORE=kura`) with gateway `https://ipfs.samourai.live`. This document archives the self-hosted Kubo node setup, CAR backup/restore automation, and Pinata rollback runbooks kept for local development or emergency rollback.

## Server Runbook (Kubo)

These steps set up a self-hosted Kubo node for production (`prod.backend.docker-compose.yml`) or staging (`staging.docker-compose.yml`). Run as `root` in the server `zenao` checkout, adjusting the compose file and domains per environment.

### 1. DNS (Gandi, zone `zenao.io`)

- `ipfs` → `A 62.210.92.144`; `ipfs.staging` → `A 51.159.98.163`.
- `pinata` → replace the CNAME to Pinata with `A 62.210.92.144`, so legacy email image links continue resolving files present on the node.

### 2. nginx Site for the Gateway

Create `/etc/nginx/sites-available/ipfs.zenao.io`:

```nginx
server {
    listen 80;
    listen [::]:80;
    server_name ipfs.zenao.io pinata.zenao.io;

    # Read-only access to /ipfs/<cid> only. No /ipns/, no RPC API.
    # The regex runs on the decoded path: it refuses "?", "/", "%", spaces
    # and CR/LF, so only a CID reaches kubo.
    location ~ "^/ipfs/[A-Za-z0-9]+\z" {
        limit_except GET HEAD { deny all; }
        proxy_pass http://127.0.0.1:8080$uri;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto $scheme;
        # Required: uploaded files are untrusted and must never run as HTML/SVG.
        add_header Content-Security-Policy "sandbox" always;
        add_header X-Content-Type-Options "nosniff" always;
    }

    location / {
        return 404;
    }
}
```

Enable and obtain TLS certificates:

```bash
ln -s /etc/nginx/sites-available/ipfs.zenao.io /etc/nginx/sites-enabled/
nginx -t && systemctl reload nginx
certbot --nginx -d ipfs.zenao.io -d pinata.zenao.io
```

### 3. Upload Body Limit on the Backend vhost

Raise `client_max_body_size` for `location = /files` inside the `api.prod.zenao.io` nginx server block:

```nginx
    location = /files {
        client_max_body_size 6m;
        error_page 413 = @upload_too_large;
        # Copy proxy_pass and real-IP headers from "location /":
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Real-IP $remote_addr;
    }

    location @upload_too_large {
        default_type application/json;
        add_header Access-Control-Allow-Origin $http_origin always;
        return 413 '{"error":"File Too Large"}';
    }
```

### 4. Restore Default Assets on a Fresh Kubo Volume

```bash
git fetch origin
while read -r cid file; do
  if [ -f "public/images/$file" ]; then src="cat public/images/$file"; else src="git show 88b6eba3:public/images/$file"; fi
  got=$($src | docker compose -f prod.backend.docker-compose.yml exec -T ipfs \
    ipfs add --cid-version=1 --raw-leaves --chunker=size-262144 --pin -Q)
  [ "$got" = "$cid" ] && echo "ok $file" || echo "MISMATCH $file: $got"
done <<'EOF'
bafkreiaknq3mxzx5ulryv5tnikjkntmckvz3h4mhjyjle4zbtqkwhyb5xa mail-calendar-icon.png
bafkreidfskfo2ld3i75s3d2uf6asiena3jletbz5cy7ostihwoyjclceqa mail-pin-icon.png
bafybeigirez6x4hn5ghchng5eoxoi2bkcglaybuz4np6joub6zja5om6l4 manifesto-image.png
bafybeidrbpiyfvwsel6fxb7wl4p64tymnhgd7xnt3nowquqymtllrq67uy user-default-avatar.png
EOF
```

### 5. CAR Backups & Restore (Kubo Only)

`scripts/ipfs-backup.sh` exports pinned objects to CAR archives and syncs them via `rclone`:

```bash
15 * * * * cd /root/zenao && scripts/ipfs-backup.sh prod.backend.docker-compose.yml /root/ipfs-backup scw:<bucket>/prod /root/ipfs-backup.env >> /var/log/zenao-ipfs-backup.log 2>&1
```

Restore from backups:

```bash
mkdir -p /root/ipfs-restore
docker run --rm --env-file /root/ipfs-backup.env -v /root/ipfs-restore:/restore \
  rclone/rclone:1.75.2@sha256:2687085f718d3c628f7fdfb77c52a1d344332aed543110bb88088f2c70d43eb5 \
  copy scw:<bucket>/prod /restore
for car in /root/ipfs-restore/*.car; do
  docker compose -f prod.backend.docker-compose.yml exec -T ipfs ipfs dag import --pin-roots < "$car"
done
```

### 6. Moving Between Kura, Kubo, and Pinata

1. Configure `ZENAO_FILE_STORE` (`kura`, `kubo`, or `pinata`), provider credentials, and gateway URL in `backend.env` and `NEXT_PUBLIC_IPFS_GATEWAY_URL`.
2. Use `copy-ipfs-files` (`-dry-run` first) when mirroring pinned CIDs from a local Kubo node to Pinata:

   ```bash
   docker compose -f prod.backend.docker-compose.yml run --rm --no-deps --entrypoint /bin/zenao-backend \
     backend copy-ipfs-files -ipfs-api-url http://ipfs:5001
   ```
