# traefik-host-path-rewrite

Traefik (Yaegi) middleware that rewrites the request path from the `Host` header using a configurable template.

Example (default template): `example.com/ueber-uns` → `/landing/example/ueber-uns`.

Built for Dokploy: leave *Custom Entrypoint* off (`web` / `websecure`), attach a shared middleware such as `host-path@file`.

## Features

1. **Smart domain extraction** — strips ports, lowercases, resolves eTLD+1 with a stdlib-only suffix table (common multi-level TLDs such as `.co.uk`; Yaegi-safe — no `embed` / `x/net`), normalizes tokens to `[a-z0-9-]`.
2. **Configurable path template** — `{domain}` placeholder; default `/landing/{domain}` (the `/landing` prefix is only a default, change it freely).
3. **Subdomain modes**
   - `ignore_subdomain` (default) — `stage.example.com` → `example`
   - `include_subdomain` — `stage.example.com` → `stage-example`
   - `subdomain_as_path` — `stage.example.com/x` → `/landing/example/stage/x` (with default template)
4. **Debug headers** — `X-Original-Host`, `X-Extracted-Domain`, `X-Rewritten-Path`
5. **Fallback** — IP / invalid host → configurable `fallbackDomain` (default `default`)

## Configuration

| Field | Default | Description |
| --- | --- | --- |
| `template` | `/landing/{domain}` | Must contain `{domain}`. Set any path prefix you need, e.g. `/sites/{domain}` or `/t/{domain}`. |
| `subdomainMode` | `ignore_subdomain` | See modes above |
| `fallbackDomain` | `default` | Used when Host is not a usable domain |

## Dokploy / Traefik setup

### Static configuration (once)

```yaml
experimental:
  plugins:
    host-path:
      moduleName: github.com/KundS-dev/traefik-host-path-rewrite
      version: v0.1.1

http:
  middlewares:
    host-path:
      plugin:
        host-path:
          template: /landing/{domain}
          subdomainMode: ignore_subdomain
          fallbackDomain: default
```

### Per service (Dokploy UI)

1. **Host:** e.g. `example.com`
2. **Middlewares:** `host-path@file`
3. Save (leave *Custom Entrypoint* disabled)

## License

Apache-2.0
