# MyBackup Server

Back up photos and videos from your iPhone or iPad to a server you control. Open MyBackup in a browser to browse your media, manage files, and share albums or individual files.

[Run the server](#run-the-server) · [Server setup guide](docs/server-setup.md)

## MyBackup for iPhone and iPad

[Download MyBackup on the App Store](https://apps.apple.com/us/app/mybackup-sftp-photo-video/id6845248187) for iOS and iPadOS 17 or later.

<p>
  <a href="docs/screenshots/ios-media.webp"><img src="docs/screenshots/ios-media.webp" width="218" alt="MyBackup on iPhone showing the Media gallery with photos grouped by date"></a>
  <a href="docs/screenshots/ios-backup.webp"><img src="docs/screenshots/ios-backup.webp" width="218" alt="MyBackup on iPhone showing Back up now, automatic backup settings, and backup status"></a>
  <a href="docs/screenshots/ios-verify.webp"><img src="docs/screenshots/ios-verify.webp" width="218" alt="MyBackup on iPhone showing the results of a completed backup verification"></a>
</p>

Choose **MyBackup Server** in the iOS app, enter your server’s HTTPS address, and sign in. Open **Backup** and tap **Back up now** for the first upload. You can also enable automatic backups, browse your uploaded photos, and verify your backups from the app.

Already have an SFTP server? Choose **SFTP** in the app to back up directly to it. MyBackup Server can also provide a web gallery and share links for that storage. [Connect existing SFTP storage](docs/server-setup.md#store-originals-on-an-sftp-server)

## Run the server

You’ll need Git and Docker with Compose. Run these commands on the computer that will store your backups.

1. Clone MyBackup and copy the example configuration.

   ```sh
   git clone https://github.com/raistlinJ/MyBackup.git
   cd MyBackup
   (umask 077; cp .env.example .env)
   ```

2. Edit `.env` and set `MYBACKUP_ADMIN_PASSWORD`. Use 12 or more characters and at most 72 bytes. Single quotes around the value preserve spaces, dollar signs, and hash signs.

3. Build and start the server.

   ```sh
   docker compose up -d --build
   ```

   On the server computer, open [http://127.0.0.1:8080](http://127.0.0.1:8080) and sign in as **admin** with the password you set. Accounts and backups are stored in the `mybackup-data` Docker volume by default.

If the server is remote, run `ssh -L 8080:127.0.0.1:8080 user@server` from your computer, then open the same local URL while the SSH session is open.

To connect from your iPhone or share links with others, give the server a reachable HTTPS address with a trusted certificate. [Set up HTTPS](docs/server-setup.md#add-https-with-nginx)

## MyBackup in your browser

Browse photos and videos by capture month and open previews, including HEIC photos. Turn on optional description search in **Settings** to find photos using phrases such as “a dog in the snow.”

<img src="docs/screenshots/web-media.webp" width="900" alt="MyBackup web Media page showing a photo grid grouped by month and a timeline">

Organize folders, upload and download original files, find exact duplicates, and restore deleted items from Trash.

<img src="docs/screenshots/web-files.webp" width="900" alt="MyBackup web Files page showing folders, original photos, and file actions">

Create read-only or read-write links for files or albums. In **Shares**, change a link’s expiration or use limit, or revoke it.

<img src="docs/screenshots/web-shares.webp" width="900" alt="MyBackup web Shares page showing shared albums and links with expiration dates and use counts">

Guests can browse a shared album, select photos or videos, and download the originals as a ZIP.

<img src="docs/screenshots/web-guest-media.webp" width="900" alt="MyBackup shared photo gallery with three photos selected and a Download ZIP button">

[Explore the web app guide](docs/web-guide.md)

## Keep the server running

| Task | Command |
| --- | --- |
| Check whether the server is running | `docker compose ps` |
| Read the server logs | `docker compose logs -f mybackup` |
| Stop the server | `docker compose stop` |
| Start it again | `docker compose up -d` |
| Update to the latest code | `git pull --ff-only`, then `docker compose up -d --build` |

Run these commands from the MyBackup checkout. If you started the service with Compose overrides, include the same `-f` flags when managing it.

The [server setup guide](docs/server-setup.md) covers removing the bootstrap password after first sign-in, storing backups on a mounted drive, connecting an existing SFTP library, and [running without Docker](docs/server-setup.md#run-the-standalone-executable).

## License

MyBackup Server is free and open source under the [MIT License](LICENSE). Third-party components and models are subject to their respective licenses.

Copyright © 2026 Jaime C. Acosta
