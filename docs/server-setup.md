# Server setup

Start with the [Docker quick start](../README.md#run-the-server) for a local installation. Use this guide for HTTPS, storage, or a standalone installation.

## Get the source

```sh
git clone https://github.com/raistlinJ/MyBackup.git
cd MyBackup
```

## Configure MyBackup

From the directory where you'll run MyBackup, create a private `.env` file from the example.

```sh
(umask 077; cp .env.example .env)
```

Edit `.env` and set `MYBACKUP_ADMIN_PASSWORD` to a password of at least 12 characters and at most 72 bytes for the first administrator. Single quotes preserve literal dollar signs, hash signs, and spaces in a password. `MYBACKUP_ADMIN_USER` defaults to `admin`.

Docker Compose, `go run .`, and the standalone binary read `.env` in the working directory. Exported environment variables take precedence. The example groups settings by where they apply. Git ignores `.env`.

## Run with Docker Compose

```sh
docker compose up -d --build
```

Compose builds `mybackup:local` with FFmpeg and a HEIC/HEIF converter. By default, it stores accounts, local backups, Trash, and upstream settings in the `mybackup-data` named volume. The web app is at [http://127.0.0.1:8080](http://127.0.0.1:8080).

After verifying the first sign-in, clear `MYBACKUP_ADMIN_PASSWORD` in `.env` and unset any exported value. Recreate the service with `docker compose up -d --force-recreate mybackup` to remove the bootstrap password from the container configuration. Use the same Compose files you used to start the service. `docker compose down` stops the service and keeps the volume.

| Compose setting | Default or purpose |
| --- | --- |
| `MYBACKUP_DATA_HOST_DIR` | Host directory for `/data`, including accounts, the SSH host key, and the default vaults. Uses the named volume when unset. |
| `MYBACKUP_HTTP_BIND` | Web listener interface. Defaults to `127.0.0.1`. |
| `MYBACKUP_HTTP_PORT` | Web port, defaulting to `8080`. |
| `MYBACKUP_SFTP_BIND`, `MYBACKUP_SFTP_PORT` | Published member SFTP interface and port. Defaults to `127.0.0.1:2022`. |
| `MYBACKUP_SECURE_COOKIES` | Set to `1` when serving the web app through an HTTPS reverse proxy. |
| `MYBACKUP_TRUST_PROXY_HEADERS` | Set to `1` when only a reverse proxy that sets `X-Real-IP` can reach the app's HTTP port. |

### Add HTTPS with Nginx

Use the Compose HTTPS override with Docker Compose v2.24.4 or later to publish the web app through Nginx. It enables secure web and guest cookies and keeps the app's HTTP listener inside Docker.

Create `nginx/ssl/` and place `fullchain.pem` and `privkey.pem` there. Compose bind-mounts that directory read-only at `/etc/nginx/ssl` in the Nginx container. Use a certificate that covers the hostname recipients will use. If your certificates live elsewhere, set `MYBACKUP_TLS_DIR` in `.env`. Existing installs can keep using `MYBACKUP_TLS_DIR=./tls`.

```sh
docker compose -f compose.yaml -f compose.https.yaml up -d --build
```

Open `https://localhost` for the default loopback binding with a certificate for `localhost`. For remote access, open the hostname on your certificate and set `MYBACKUP_HTTPS_BIND` to a reachable host address, or `0.0.0.0` for all IPv4 interfaces. Use `MYBACKUP_HTTPS_PORT` to change the default port `443`.

Include `-f compose.vaults.yaml` if you mount the vaults separately, and keep the same Compose flags for subsequent commands. After renewing the PEM files, reload them with `docker compose -f compose.yaml -f compose.https.yaml exec nginx nginx -s reload`.

For a local test, create a self-signed certificate with `localhost` and `127.0.0.1` in its SANs, then use the certificate to verify the HTTPS endpoint.

```sh
(
  umask 077
  mkdir -p nginx/ssl
  openssl req -x509 -newkey rsa:2048 -nodes -days 30 \
    -keyout nginx/ssl/privkey.pem -out nginx/ssl/fullchain.pem -subj '/CN=localhost' \
    -addext 'subjectAltName=DNS:localhost,IP:127.0.0.1'
)
docker compose -f compose.yaml -f compose.https.yaml up -d --build
curl --cacert nginx/ssl/fullchain.pem https://localhost/
```

## Run the standalone executable

Use Go 1.26 or later to build the executable. It embeds the web client and runs on the target machine without a Go installation. Install FFmpeg and FFprobe for video thumbnails, additional image previews, and more video capture-date formats. For tiled HEIC/HEIF photos on Linux, install `heif-thumbnailer` with HEVC decoding support. macOS can use its built-in `sips` converter. JPEG, PNG, and GIF thumbnails also work with the built-in decoder.

For the first run, set `MYBACKUP_ADMIN_PASSWORD` in `.env`. The standalone executable can also read the bootstrap password from a private text file via `MYBACKUP_ADMIN_PASSWORD_FILE`. MyBackup uses the bootstrap password when it creates the account database.

```sh
CGO_ENABLED=0 go build -trimpath -o mybackup .
./mybackup
```

To build for a different machine, set `GOOS` and `GOARCH`. This example targets an ARM64 Linux server.

```sh
mkdir -p dist
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o dist/mybackup-linux-arm64 .
```

For a local run on a different web port, set `MYBACKUP_HTTP_ADDR=127.0.0.1:8081` in `.env`. With Compose, set `MYBACKUP_HTTP_PORT=8081` in that file.

## Choose where user files are stored

### Store all Docker data in a host directory

Set `MYBACKUP_DATA_HOST_DIR=./data` in `.env` to bind-mount a project subdirectory at `/data`. You can also use an absolute path. On startup, Compose creates the directory if needed. The `mybackup-init` service gives an empty directory to UID/GID `10001` with mode `0700` before MyBackup starts. Populated directories keep their existing ownership and permissions.

For an existing deployment using the named volume, copy the contents while MyBackup is stopped. Use an empty destination and keep your usual Compose project name and file options. This HTTPS example copies the database, host key, and default vaults before switching the mount.

```sh
docker compose -f compose.yaml -f compose.https.yaml stop mybackup
MYBACKUP_DATA_HOST_DIR=./data docker compose -f compose.yaml -f compose.https.yaml run --rm mybackup-init
MYBACKUP_DATA_HOST_DIR= docker compose -f compose.yaml -f compose.https.yaml run --rm --no-deps \
  --volume "$(pwd)/data:/migration" --entrypoint /bin/sh mybackup -ec '
    test -f /data/accounts.json || { echo "Account database missing from source volume" >&2; exit 1; }
    contents=$(ls -A /migration)
    test -z "$contents" || { echo "Destination must be empty" >&2; exit 1; }
    cp -a /data/. /migration/
  '
```

After the copy succeeds, set `MYBACKUP_DATA_HOST_DIR=./data` and run `docker compose -f compose.yaml -f compose.https.yaml up -d`. Compose recreates the service container with the new mount. The copied database preserves all accounts and passwords. The original volume remains available for recovery.

### Store only the vaults in a host directory

MyBackup creates a private `<username>--<id>` directory when you create an account. It contains `files/`, which is the root of that user's local web library, and `trash/` for items moved to Trash. The default base directory is `vaults/` inside `MYBACKUP_DATA`.

For a standalone deployment, set `MYBACKUP_VAULTS_DIR` in `.env` to the desired base directory. The process must be able to create or write to that directory.

For Docker Compose, create the base directory on the host and grant the container's UID and GID `10001` access. On a Linux host with standard Docker user mapping, you can run `sudo install -d -m 0700 -o 10001 -g 10001 /srv/mybackup-vaults`. With Docker Desktop on macOS, use a shared host directory such as `$HOME/MyBackupVaults`. Set `MYBACKUP_VAULTS_HOST_DIR` in `.env` and include both Compose files in your commands.

```sh
docker compose -f compose.yaml -f compose.vaults.yaml up -d --build
```

This mounts the host directory at `/vaults` in the container. The account database and SSH host key stay in the configured `/data` mount.

To switch an existing deployment to a new base directory, stop MyBackup and copy the entire contents of the old vault base to the new one, preserving directory names, ownership, and permissions. MyBackup checks for the existing vaults at startup. If moving from the default Compose volume to an empty host directory, set `MYBACKUP_VAULTS_HOST_DIR` as above and run the following before starting with both Compose files.

```sh
docker compose stop mybackup
docker compose -f compose.yaml -f compose.vaults.yaml run --rm --no-deps \
  --entrypoint /bin/sh mybackup \
  -c 'set -e; test -z "$(ls -A /vaults)"; if [ -d /data/vaults ]; then cp -a /data/vaults/. /vaults/; fi'
```

### Repair permissions on host-mounted data

On Linux with standard Docker user mapping, MyBackup runs as UID/GID `10001:10001`. If startup fails with `open /data/.server.lock: permission denied`, use the directory in `MYBACKUP_DATA_HOST_DIR` as `data_dir`. If duplicate scans succeed but moving imported copies to Trash fails, use the affected user's imported folder. The move needs write access to both the copy's parent directory and the account's `trash/` directory.

```sh
data_dir='./data'

docker compose -f compose.yaml -f compose.https.yaml stop mybackup
sudo chown -hR 10001:10001 -- "$data_dir"
sudo chmod -R u+rwX -- "$data_dir"
docker compose -f compose.yaml -f compose.https.yaml up -d
```

Use the same Compose files you normally use to start MyBackup. If you use `compose.vaults.yaml`, imported files are under `MYBACKUP_VAULTS_HOST_DIR`. The repair gives MyBackup read and write access to files and traversal access to directories while preserving accounts and file contents. After repairing an import, scan again before moving duplicates.

## Store originals on an SFTP server

1. On the standalone SFTP server, give a dedicated storage account a key and read/write access to the existing libraries. Prepare a members directory and a separate private state directory (mode `0700`) on the same filesystem. MyBackup uses the latter for staging, Trash, and login proofs.
2. Sign in to the MyBackup web app as administrator and open **Users → Upstream SFTP**. Enter the hostname, port, verified SHA256 host-key fingerprint, storage username, its unencrypted private key, and both directory paths as seen by that account. Use HTTPS when administering a remote installation.
3. Under **Member libraries and direct transfers**, select each existing account’s library by absolute path. Leaving it blank uses its assigned folder under the members directory, or creates a private account-ID folder for an existing local user. Future members can adopt an existing folder through **Users → Add user → SFTP folder**.
4. For camera backup, vault members can connect to **MyBackup’s SFTP endpoint** with their MyBackup password or registered SSH key. Each login starts at the root of its assigned library. MyBackup uses the storage account to write upstream. To offer direct transfers as well, provision a separate login on the standalone server with permission to the member’s library. Under **Member libraries and direct transfers**, enter its **Direct SFTP username** and the library path as that login sees it. For example, the storage account might see `/backups/members/maya` while Maya sees `/library`. Keep state, library roots, and their ancestors under trusted control. For untrusted direct writers use an SFTP-only account confined to its library and prohibit creating symbolic or hard links and alternate shell access to the managed tree.
5. Optionally bind the storage OS login to an existing MyBackup administrator under **OpenSSH administrator sign-in**. That administrator then uses **Sign in with OpenSSH → Admin mode**. The optional HTTPS system accounts console can be used to provision real OS accounts.
6. Choose **Verify and apply**. MyBackup checks the SSH host key, service login, and library paths before switching. Active web sessions sign out and member SFTP clients must reconnect. The service keeps originals in place and isolates guest links when the storage location or library mappings change. Clients connected directly to the standalone host can continue transferring while MyBackup is offline.

MyBackup serves HTTP(S) and member SFTP. Both endpoints use the same library-relative paths. With a standalone library root of `/library`, a member upload to `/Photos/2026-12/clip.mov` is the same original as `/library/Photos/2026-12/clip.mov` on the standalone connection. The member listener defaults to `127.0.0.1:2022` and reuses the SSH host key in the data directory. Configure a reachable interface and hostname for phone access. The admin configuration and private key are saved under `MYBACKUP_DATA/upstream-sftp.json` with owner-only permissions. Existing installations using `MYBACKUP_SFTP_STORAGE_CONFIG` can import their previous configuration automatically. Saving from the admin page takes precedence on subsequent starts.

- **Index and thumbnails.** The service keeps its SQLite catalog, duplicate hashes, and generated thumbnails under `MYBACKUP_DATA/sftp-cache/`. It checks libraries at startup, about once a minute after each background pass, and on demand. Files opens the live remote folder. The gallery reuses metadata for files whose size and modification time match. A manual Media refresh rebuilds derived data for that library, including when an external tool has preserved both size and timestamp. Originals download over SFTP as needed. Some video previews temporarily stage a private seekable file on the MyBackup machine.

## Use OpenSSH with a mounted workspace

Run the MyBackup HTTPS service on the OpenSSH host to give its users Files, Media, Duplicate Scan, Trash, shared folders, and guest links over the files they already store there. The service must stay online for guests to open links. The initial MyBackup administrator performs the server setup. SFTP users sign in with their existing host accounts.

1. Give each mapped user a dedicated workspace. Its `files/` directory holds everything visible in the library. Its sibling `trash/` holds recoverable deletions. Keep both on the same filesystem with hard-link and atomic rename support. To use an existing library in place, choose its parent if the directory is named `files`, or arrange the filesystem layout so that the service sees it at `files/` and can move items to `trash/` on that same mount.
2. Create a third sibling directory named `.mybackup-login/`. The mapped SFTP user must be able to create proof files there. MyBackup must be able to read and remove them. Restrict the directory and its ancestors so **only that identity and trusted service administrators** can write, replace, or redirect it. Use a private owner or dedicated per-user group and inherited ACLs as appropriate. Make files and Trash readable and writable by both the account and the unprivileged MyBackup service. The mapping delegates access to the whole library through that service.
3. Save the following configuration outside the writable workspaces. Set `MYBACKUP_EXTERNAL_SFTP_CONFIG` to its absolute path and restart MyBackup. Replace the example fingerprint with the SHA256 fingerprint of the SSH host key used by clients. For example, on the OpenSSH host, run `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub -E sha256` for an Ed25519 key.
4. Serve the gateway at an HTTPS address reachable from the phone and from people opening links. For an admin account, set `allowAdmin` and point `accountsURL` at the host’s HTTPS Cockpit console. Cockpit authenticates the operator and enforces the host’s privileges for account changes. [Cockpit account management](https://cockpit-project.org/guide/latest/features.html)

```json
{
  "host": "sftp.example.com",
  "port": 22,
  "fingerprint": "SHA256:REPLACE_WITH_THE_HOST_KEY_FINGERPRINT",
  "accountsURL": "https://sftp.example.com:9090",
  "users": [
    {
      "username": "maya",
      "id": "maya-001",
      "workspace": "/srv/sftp/maya/backup",
      "remoteWorkspace": "/backup",
      "allowAdmin": true
    },
    {
      "username": "sam",
      "id": "sam-001",
      "workspace": "/srv/sftp/sam/backup",
      "remoteWorkspace": "/backup",
      "allowAdmin": false
    }
  ]
}
```

Here, each account sees its own `/backup` inside its SFTP chroot, and backs up to `/backup/files/Photos`. `workspace` is the actual path MyBackup can open. A container needs that workspace mounted read-write and the configuration mounted read-only, with the environment variable pointing to the container path. If MyBackup runs on another machine, it needs a filesystem mount with the same storage and rename semantics. An SFTP hostname alone suffices for direct iOS camera backup.

Use a stable, unique `id` for each identity. Adding a Linux user in Cockpit gives them a host account. To give that account vault features, provision its workspace, add its mapping and restart the service. When retiring an identity, remove its mapping and restart to end its MyBackup sessions and disable its guest links. Never reuse its ID for another person. Locking a host account affects new SSH authentications according to the host’s SSH policy. Existing MyBackup sessions last up to 12 hours, and guest links have their own revocation and expiration.

In the browser, select **Sign in with OpenSSH** to sign in with a host password. On iPhone or iPad, choose **Back up to SFTP** and enter the **Vault service URL**. The phone verifies the SSH host key and writes a single-use proof over SFTP, so the vault service receives neither the SSH password nor the private key. **Admin mode** requests the system account console for the session.

## Configure hosting

The HTTP listener defaults to loopback. For network access, serve the web app over HTTPS. You can configure a certificate in MyBackup or run it behind a TLS reverse proxy pointed at the loopback web listener. Pass the external `Host` header through the proxy and enable secure cookies there.

| Environment variable | Default or purpose |
| --- | --- |
| `MYBACKUP_DATA` | `./data`. Holds the account database, SSH host key, and the default vault directory. |
| `MYBACKUP_VAULTS_DIR` | `vaults/` inside `MYBACKUP_DATA`. Holds users' files and Trash. |
| `MYBACKUP_ADMIN_USER` | `admin`. Applies during first startup. |
| `MYBACKUP_ADMIN_PASSWORD`, `MYBACKUP_ADMIN_PASSWORD_FILE` | Bootstrap password or file containing it. |
| `MYBACKUP_HTTP_ADDR` | `127.0.0.1:8080` |
| `MYBACKUP_SFTP_ADDR` | Standalone executable’s member listener, default `127.0.0.1:2022`. |
| `MYBACKUP_SFTP_HOST`, `MYBACKUP_SFTP_ADVERTISED_PORT` | Member endpoint shown to clients. Defaults to the web request hostname and listener port. |
| `MYBACKUP_TLS_CERT`, `MYBACKUP_TLS_KEY` | Paths to a PEM certificate and key for built-in HTTPS. |
| `MYBACKUP_SECURE_COOKIES` | Set to `1` behind an HTTPS reverse proxy. Built-in HTTPS enables secure cookies automatically. |
| `MYBACKUP_TRUST_PROXY_HEADERS` | Set to `1` when the HTTP listener is accessible only through a reverse proxy that sets `X-Real-IP`. This preserves per-client sign-in rate limits. The Nginx override sets it automatically. |

Use one MyBackup process per data directory and vault base. Store the vault base on a filesystem with enough capacity for active files and Trash. Disabling or removing a MyBackup account revokes its MyBackup access and preserves its library. Revoke any direct SFTP login separately on the storage host. To recover the data into another account, copy it from the preserved vault as the server operator. For a recoverable copy of the server, back up `MYBACKUP_DATA`, including `accounts.json`, `ssh_host_ed25519_key`, and any saved upstream configuration, as well as any separately configured vault directory. Keep `shares.json`, `shared-folders.json`, and `share-link-key.json` together when restoring shared folders and copyable links.

## Development

Run the server from source with `go run .`. It uses the same configuration as the standalone executable. The browser assets live in `web/` and are embedded at build time.

```sh
go test ./...
go vet ./...
```
