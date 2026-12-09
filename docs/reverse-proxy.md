# Running lite-cloud behind a reverse proxy

A reverse proxy in front of lite-cloud adds HTTPS and a domain name. Any proxy
works if it allows a few things:

- **Big request bodies.** The web UI and the Android app upload in 32 MB chunks,
  and the server accepts up to 64 MB per chunk. WebDAV clients upload a whole file
  in one request, so allow unlimited bodies if you use WebDAV.
- **Streaming in both directions.** Don't buffer uploads or downloads. Search
  results, video seeking and large downloads all stream.
- **Long timeouts.** A chunk over a slow mobile link or a long download can take
  minutes.

Then, in lite-cloud's config:

- `base_url` is the public `https://` address. Share links use it, and `https://`
  marks the login cookie Secure.
- `trusted_proxies` holds the proxy's address. lite-cloud then believes its
  `X-Forwarded-For` header, so login rate limiting and logs see real clients. Leave
  it empty without a proxy, so clients can't fake their address.
- With the proxy on the same machine, listen on `127.0.0.1:8080` so lite-cloud
  isn't reachable around the proxy.

The examples use `cloud.example.com` and lite-cloud at `127.0.0.1:8080`. Replace
both with your own.

## Caddy

Caddy gets and renews the certificate on its own, and it streams without
buffering by default.

```caddy
cloud.example.com {
	reverse_proxy 127.0.0.1:8080
}
```

Set `trusted_proxies = ["127.0.0.1", "::1"]`.

## nginx

```nginx
server {
    listen 443 ssl;
    http2 on;
    server_name cloud.example.com;

    ssl_certificate     /etc/letsencrypt/live/cloud.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/cloud.example.com/privkey.pem;

    client_max_body_size 0;          # no limit (WebDAV); at least 80m for the app
    proxy_request_buffering off;     # stream uploads straight through
    proxy_buffering off;             # stream downloads and search results
    proxy_read_timeout 1h;
    proxy_send_timeout 1h;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}

server {
    listen 80;
    server_name cloud.example.com;
    return 301 https://$host$request_uri;
}
```

Set `trusted_proxies = ["127.0.0.1", "::1"]`.

## Traefik (Docker labels)

Put lite-cloud and Traefik on a shared network, and add labels to the lite-cloud
service in `compose.yaml`. You can then remove its `ports:` section.

```yaml
services:
  lite-cloud:
    # ... as in deploy/docker/compose.yaml, without ports:
    environment:
      LITE_CLOUD_BASE_URL: https://cloud.example.com
      LITE_CLOUD_TRUSTED_PROXIES: 172.16.0.0/12   # the Docker network range
    networks: [proxy]
    labels:
      traefik.enable: "true"
      traefik.http.routers.lite-cloud.rule: Host(`cloud.example.com`)
      traefik.http.routers.lite-cloud.entrypoints: websecure
      traefik.http.routers.lite-cloud.tls.certresolver: letsencrypt
      traefik.http.services.lite-cloud.loadbalancer.server.port: "8080"

networks:
  proxy:
    external: true
```

Traefik streams and has no body size limit by default. If your entrypoint sets
`respondingTimeouts.readTimeout`, raise it (or set `0`) so slow uploads aren't cut off.

## Nginx Proxy Manager

1. Add a Proxy Host: domain `cloud.example.com`, scheme `http`, the lite-cloud
   host's address and port `8080`.
2. On the *SSL* tab, request a certificate and turn on *Force SSL* and *HTTP/2*.
3. On the *Advanced* tab, paste:

   ```nginx
   client_max_body_size 0;
   proxy_request_buffering off;
   proxy_buffering off;
   proxy_read_timeout 1h;
   proxy_send_timeout 1h;
   ```

Put NPM's address in `trusted_proxies`: its LAN address if it runs on another
machine, or the Docker network range if both run in Docker on the same host.

## Without a domain

On a home network you don't need a proxy. Set `base_url` to
`http://<server-address>:8080` and leave `trusted_proxies` empty. Cookies aren't
marked Secure over plain HTTP, so only do this on a network you trust. For access
from outside without opening ports, a VPN such as WireGuard or Tailscale works
well: use the VPN address in `base_url`.

## Check it

```bash
curl -I https://cloud.example.com/healthz     # HTTP/2 200
```

Then sign in, upload a file larger than 64 MB from the web UI, and open a share link
in a private window.
