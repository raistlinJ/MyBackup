# Web app guide

Use the [Docker quick start](../README.md#run-the-server) to get MyBackup running.

## Get started

1. Open MyBackup at [http://127.0.0.1:8080](http://127.0.0.1:8080) or at your configured HTTPS address. Sign in with the administrator account from `.env`.
2. Open **Users** to create a separate account for each person. Users can change their own password and add SSH public keys under **Account**.
3. Open **SFTP connection** for the host, port, and server key fingerprint. Verify the fingerprint before trusting the connection in your SFTP client.
4. Open **Files** and browse to the destination. Choose **New folder** to create an empty folder, or **Upload files** or **Upload folder** to copy items from your device. MyBackup streams uploads to storage and skips existing filenames. If you supply your own reverse proxy, configure its request body size to support your largest files. For a folder backup that includes empty directories, use SFTP.

```sh
sftp -P 2022 maya@mybackup.example.com
```

At the `sftp>` prompt, run `put -pR /path/to/Photos` to upload a directory and preserve file modification times. Duplicate scans use those timestamps to match a date range.

## Browse files and media

SFTP and the web client use the same files on disk. While **Media** or **Files** is visible, the browser checks for SFTP changes every few seconds and looks for edits made directly on the host roughly every 30 seconds.

Opening **Files** or **Media** reads the current contents of your vault, including changes made while MyBackup was stopped. Returning to the browser view rechecks the listing, and **Refresh** checks it on demand. To bring in existing files, create the account and upload over SFTP or copy files directly into that account's `files/` directory. Host imports must give MyBackup access to the files and write access to their parent directories. See [Repair permissions on host-mounted data](server-setup.md#repair-permissions-on-host-mounted-data).

In **Files**, click **Name**, **Modified**, or **Size** to sort the current folder. Click the same heading again to reverse the order. Filename search covers all pages and ignores case by default. Select **Regex** to match a regular expression. Use `(?i)` to ignore case in a regex, as in `(?i)\.(jpg|heic)$`.

Tap a filename to open its preview. Supported media plays in the browser, and common text files show up to the first 256 KiB. You can download the original from the preview. On phones, swipe a row left to reveal **Share** or right to open the **Move to Trash** confirmation.

Use the checkbox to the left of **Name** to select every file and folder in the current listing, including items on other pages. The selection bar offers **Download**, **Move to Trash**, and **Share selected**. One file downloads in its original format. A folder or multiple items download as one ZIP streamed by the server. When you search, **Download** and **Move to Trash** apply to selected matches. **Move to Trash** asks for confirmation. Open **Trash** to restore items or delete them permanently.

On phones, the navigation button opens a left drawer with all sections and SFTP connection details. In **Files**, **Media**, or **Trash**, tap **Select** to show checkboxes. Tap **⋯** beside the selection count for actions or **Cancel** to clear the selection and return to browsing. While browsing **Files**, the **⋯** beside the folder path opens folder actions. Tap the bottom search bar to see your last seven searches or run a new one with the optional **Regex** toggle.

In **Trash**, search by filename with optional **Regex** and sort by **Name**, **Moved to Trash**, or **Size**. Select individual items or use the checkbox next to **Name** to select every match, then choose **Restore** or **Delete permanently**. On mobile, tap **Select** and open the ellipsis for bulk actions. Restoring returns items to their original locations. If a location is occupied, the item stays in Trash. Swipe left on a Trash row to reveal **Restore**, or swipe right to open the permanent-delete confirmation for that item.

Use **Upload media** in **Media** to file photos, videos, and audio in `Photos/<month-year>`, such as `Photos/December-2026`. The server uses the upload date in UTC and creates the folder as needed. Existing filenames in that folder are skipped.

On iPhone and iPad, Safari’s **Photo Library** picker can send a JPEG in place of a HEIC photo. To preserve the HEIC format, use **Choose Files** and select the `.heic` file from Files. In Photos, **Share → Options → Current** keeps the selected file format when saving to Files. MyBackup stores the bytes it receives. **Download original** retrieves those bytes, and previews may use JPEG for display. [Apple’s photo sharing guide](https://support.apple.com/guide/iphone/share-photos-and-videos-iphf28f17237/ios)

**Media** groups photos, videos, and audio by capture month, newest first. Scroll through the gallery, use the timeline on desktop, or tap **Jump to month** on mobile. The mobile dropdown opens beside the picker and highlights the current month. Month headings appear while thumbnail tiles load as you approach them.

Select items in **Media** and choose **Download** in the selection bar. On a phone, tap **Select**, choose the items, and open the **⋯** menu to find **Download**. One file downloads in its original format. Multiple items download as one ZIP with their folder paths preserved.

When a file has a capture date, the gallery uses it even if the file was uploaded later. If the capture date includes a time zone, MyBackup uses that calendar month. Dates without a time zone use UTC. Files without a readable capture date use the date they were added to the vault when the filesystem records it, with file timestamps as a fallback.

While previewing an image, use **Previous image** and **Next image** or the left and right arrow keys to move through the photos in the current view. MyBackup opens HEIC images directly in browsers that can decode them and requests a JPEG preview if native decoding fails.

## Search by description

Select your username in the top-right corner to open **Settings**, then turn on **Description search** in **Search settings**. The first scan can take a long time and continues on the server after you leave the page. **Search settings** reports how many photos have been indexed or skipped and, once the index is complete, shows when it finished and the size of the stored search data for your library. Use the search bar in **Media** to find photos with phrases such as “a dog in the snow.” Each result shows its filename and capture date. Search supports capture-date filters and the current Media folder.

While the job runs, select the indexing indicator next to your username to open **Search settings**. **Stop indexing** pauses the job and keeps its progress. **Start indexing** resumes the job and picks up new or changed photos. Turning description search off hides the search bar in **Media** while the background job continues. **Delete index** stops the job and removes the saved index for your library. **Rebuild index** replaces it with a fresh background scan. Both actions ask for confirmation.

Description search is off by default for each library. It uses a CPU-only model on the MyBackup server and stores its index under `MYBACKUP_DATA/description-search/`. The first time it runs, the server downloads the pinned model (about 156 MB) and its runtime dependencies. Setup requires access to Hugging Face and the npm registry. The Docker image includes Node.js and npm. For a native install, put a current Node.js release and npm on the server's `PATH`.

## Review duplicates

1. Choose **Duplicates** and scan all files in your account, a folder and its subfolders, or an inclusive date range based on modification time in UTC.
2. Review each group and pick the copy to keep. MyBackup groups files by size and SHA-256 content, so identical files match across names and folders.
3. Move the selected copies to **Trash**. The server checks that the files are still duplicates before moving them. Restore an item to its original path or permanently delete it from Trash to free its storage.

If the browser detects SFTP changes while you review results, it prompts you to scan again and keeps your current selections.

**Select extra copies** can queue a large move. MyBackup verifies the file contents and starts with the first verified copy, then moves the rest in small batches. Hover over or tap **Working** in the top bar to see verification and move progress. Choose **Cancel move** to stop remaining work. Files already moved stay in Trash and can be restored. You can close the browser once the move is queued. Return to **Duplicates** to see the outcome. The queue lives in server memory. After a restart, scan again to pick up the remaining copies. For errors involving host imports, see [Repair permissions on host-mounted data](server-setup.md#repair-permissions-on-host-mounted-data).

## Share a file or folder

In **Files**, use the Share action on a file or folder. Folder links allow browsing and downloading by default. Turn on **Allow others to upload media** to let recipients add files, then set a maximum per file and a total for the link in MB. Each can be set to **No limit**. Only the owner can remove items from a shared folder. An individual file link also has an **Allow replacement** option. Set a maximum number of uses or choose **Public (unlimited)** to let anyone with the link open it. Choose an expiration or **Never expires**, then copy the link.

The recipient opens the link and selects **Open share**. Starting a new browser session counts as one use. Reopening a share in the same browser uses the active session when its guest cookie is still present. Set **Browser session** to one hour, 24 hours, seven days, or **Never expires**. A link's expiration still ends all its sessions. A session with no deadline remains available while the browser retains its guest cookie. Under **Shares**, choose **Edit link** to update these settings. Shorter session durations cap open sessions from the time you save. Longer durations apply to new sessions. Previous uses count toward the updated use limit. Older links that ran out of uses may need a replacement URL when you allow more uses. Choose **Revoke** to end access immediately.

In a shared folder's **Media** tab, use **Select** to see the total size and download the chosen originals. On iPhone and iPad, **Save to Photos** opens large videos in MyBackup. The app can resume an interrupted save from its last completed part while guest access is valid, even while signed out.

On a shared-folder link, select files and folders individually or use **Select all** in the current folder. Choose **Download selected** to save them together as a ZIP with their folder structure.

For recipients outside your machine, create and copy the link while using MyBackup at its reachable HTTPS address. Files uploaded through a share appear in the owner's vault and are available through SFTP.

## Share selected files and folders

Select the items you want to share and choose **Share selected** in **Files** or **Media**. Create a named shared folder or add the selection to an existing one. Each shared folder stores references to paths in your vault, so existing files stay in place and use no extra file storage. A folder reference includes its current contents. If you move or rename an item over SFTP, add its new path to share it again.

In **Media**, check the box beside a month to select that month’s items of the current media type. On desktop, drag a box around thumbnails to select a group. On phones, tap **Select** and start dragging sideways across thumbnails to draw the box. A vertical swipe scrolls the gallery.

Use **Shares** to find your shared folders, upload files or folders to them, and create additional links for the same collection. With **Allow others to upload media** enabled, guests can add files and folders from either the Media or Files view. Both limits apply to guest uploads. The total counts all successful uploads through the link, including files later removed from the share. Owners can upload through **Shares** at any size their server supports.

On mobile, swipe a shared folder or link left to create a link for that item. Swipe right to confirm removing the shared folder or revoking the link.

Each shared folder has one upload directory at `Shared uploads/<folder-name>--<folder-id>/` in the owner's vault. Owner and guest uploads go there, preserving any nested folder structure. To find the stored path of an upload, open **Shares** and expand **View items**. Earlier uploads can also be found there at their recorded paths.

In **Shares**, choose **Remove** to permanently delete a shared folder's collection and revoke its links, including redeemed links. The original files and contributed uploads stay in the vault and are available through SFTP. Collections archived by older versions can still be restored or permanently deleted under **Removed shared folders**.
