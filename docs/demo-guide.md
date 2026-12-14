# VaultSync University Demonstration Guide

This walkthrough verifies all four required demonstration scenarios on the running 6-server local stack (`docker compose up -d --build`).

## Development Accounts (Local / Dev Mode Only)
- **Admin**: `admin@example.com` / `password`
- **Normal User**: `user@example.com` / `password`

## Test Case 1: Folder Creation Across All 3 Storage Servers
1. Log in as `admin@example.com` at `http://localhost:3000`.
2. Navigate to **My Files** and click **New Folder**.
3. Enter `Private folder` and submit.
4. Inspect the three storage containers' directories:
   ```bash
   docker compose exec storage-primary ls -la /srv/distributed-storage/metadata/folders
   docker compose exec storage-secondary ls -la /srv/distributed-storage/metadata/folders
   docker compose exec storage-archive ls -la /srv/distributed-storage/metadata/folders
   ```
   All three nodes contain the folder directory and `<folder_id>.json` metadata marker.

## Test Case 2: File Upload, Replication & Archive Preservation
1. Open `Private folder` and drag-and-drop (or select) a file (e.g., `thesis-draft.pdf`).
2. Observe the upload progress bar and status badges transition to `Uploaded` -> `Replicated` -> `Archived`.
3. Verify the file checksum and presence on all three nodes:
   ```bash
   docker compose exec storage-primary ls -la /srv/distributed-storage/files
   docker compose exec storage-secondary ls -la /srv/distributed-storage/files
   docker compose exec storage-archive ls -la /srv/distributed-storage/archive
   ```

## Test Case 3: File Deletion & Archive Recovery
1. Click the actions menu (`...`) on `thesis-draft.pdf` -> **Delete**.
2. Confirm deletion.
3. Verify:
   - `/srv/distributed-storage/files/<storage_key>` is removed on both `storage-primary` and `storage-secondary`.
   - `/srv/distributed-storage/archive/<file_id>/<version_id>` remains intact on `storage-archive`!
   - Open **Version History** (or enable **Show deleted files** in **My Files**), download the archived version, and click **Restore** to recover it as a new current version.

## Test Case 4: Synchronization & Drift Repair (`Sync` Button)
1. Simulate replica drift by corrupting or deleting a file on `storage-secondary`:
   ```bash
   docker compose exec storage-secondary sh -c 'rm -f /srv/distributed-storage/files/obj_*'
   ```
2. Click the **Sync** button in the top header or **Synchronization Center**.
3. Observe the real Sync Run report:
   - Missing/corrupted replica on Secondary is detected via SHA-256 mismatch and repaired from Primary.
   - Deleted tombstoned files stay deleted on Primary and Secondary.
   - Archive historical versions remain untouched.
