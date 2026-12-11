# Web deployment

Runs Lab411 so students only need a browser: open `https://<LAB411_DOMAIN>`, log in, work in
the VM consoles. Nothing to install on lab PCs.

```
browser ──HTTPS──▶ Caddy (TLS, security headers, Coraza WAF) ──▶ Lab411 server (API + web app)
                                                                   ├─▶ MongoDB, Redis (internal only)
                                                                   └─▶ Proxmox nodes
```

## Try it without a lab (demo mode)

Runs the full stack (HTTPS, WAF, server, databases) against a fake Proxmox with two nodes,
templates and student machines, plus demo accounts:

```bash
cd deploy
docker compose --env-file demo/demo.env -f docker-compose.yml -f demo/docker-compose.demo.yml up -d --build
open https://localhost      # accept the local certificate warning
```

| Account | Password |
|---|---|
| `ucitel@skola.cz` (teacher) | `Ucitel123!` |
| `jan.novak@skola.cz`, `eva.mala@skola.cz`, `petr.dvorak@skola.cz` | `Student123!` |

Starting, stopping, creating from templates, deleting, networking and all teacher views work;
VM consoles cannot connect because there are no real VMs. Machines reset when the
`fake-proxmox` container restarts. Stop with the same command and `down -v` instead of `up …`.

## Requirements

- A Linux server (VM is fine) with Docker and the Compose plugin, on a network that reaches the
  Proxmox API (port 8006) and, for CVE labs, the nodes over SSH.
- Both repositories checked out side by side:
  ```
  lab411/
  ├── vm-manager/            # frontend is built from vm-manager/frontend
  └── vm-manager-backend/    # you are here
  ```
  (Or set `FRONTEND_SRC` in `.env` to the frontend's path.)
- A DNS name for the server that lab PCs resolve, e.g. `lab411.skola.cz`.

## Install

```bash
cd vm-manager-backend/deploy
cp .env.example .env
$EDITOR .env          # domain, database passwords, Proxmox account
docker compose up -d --build
docker compose logs -f backend   # wait for "serving web frontend"
```

Then open `https://<LAB411_DOMAIN>`.

### Proxmox account

Use a dedicated Proxmox user rather than `root@pam`, with permissions to manage VMs, containers
and SDN/networking on the nodes Lab411 uses.

### SSH key for CVE labs (optional)

Deploying CVE lab containers runs `pct` on the Proxmox node over SSH. Put a private key whose
public half is in the nodes' `/root/.ssh/authorized_keys` into `deploy/ssh/`:

```bash
cp ~/.ssh/lab411_ed25519 ssh/id_ed25519
sudo chown 10001 ssh/id_ed25519 && chmod 600 ssh/id_ed25519   # the server runs as uid 10001
```

Without it everything else works; CVE containers are created but their vulnerable service is not
configured (the server log says so).

## HTTPS certificate

Set `LAB411_TLS` in `.env`:

| Value | When |
|---|---|
| `internal` (default) | School LAN only. Caddy runs its own certificate authority. Install its root certificate on lab PCs once (e.g. via GPO): `docker compose cp caddy:/data/caddy/pki/authorities/local/root.crt .` |
| `admin@skola.cz` | The domain is reachable from the internet on ports 80/443: free Let's Encrypt certificate, renewed automatically. |
| `/certs/cert.pem /certs/key.pem` | The school already has a certificate: put both files in `deploy/certs/`. |

## Web application firewall

Caddy includes [Coraza](https://coraza.io) with the OWASP Core Rule Set. `LAB411_WAF_MODE`:

- `DetectionOnly` (default): requests that would be blocked are only logged
  (`docker compose logs caddy | grep -i coraza`). Start here.
- `On`: such requests are blocked with 403. Switch after a few lessons without false positives.
  Lab templates whose text contains exploit commands may trip the rules; check the log if a
  teacher cannot save one.
- `Off`: firewall disabled.

## Operations

```bash
docker compose pull && docker compose up -d --build   # update (after git pull in both repos)
docker compose logs -f backend caddy                   # logs
docker compose exec mongo mongodump --archive -u "$MONGO_ROOT_USER" -p "$MONGO_ROOT_PASSWORD" \
  --authenticationDatabase admin > backup-$(date +%F).archive   # backup users, labs, audit log
```

What else is published:

- Ports 80/443: Caddy (80 only redirects to HTTPS and serves certificate challenges).
- Ports 5920–5999: the optional "VNC Klient" feature, which lets desktop VNC viewers connect
  directly. Set `BACKEND_IP` to the server's LAN address, or remove the port range from
  `docker-compose.yml` if you don't use it. Browser consoles don't need it.

MongoDB and Redis are only on an internal Docker network and have passwords.

## Existing data

To move an existing installation, dump the old database and restore it into this one
(`mongorestore`). Existing passwords keep working: legacy SHA-256 hashes are upgraded to bcrypt
on each user's next login.
