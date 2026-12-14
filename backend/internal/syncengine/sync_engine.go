package syncengine

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"vaultsync/backend/internal/audit"
	"vaultsync/backend/internal/models"
	"vaultsync/backend/internal/service"
	"vaultsync/backend/internal/storageclient"
	"vaultsync/backend/internal/worker"
)

// FileSyncDecision represents the reconciliation decision for a file object.
type FileSyncDecision string

const (
	DecisionInSync             FileSyncDecision = "in_sync"
	DecisionRepairSecondary    FileSyncDecision = "repair_secondary"
	DecisionHealPrimary        FileSyncDecision = "heal_primary"
	DecisionMissingEverywhere  FileSyncDecision = "missing_everywhere"
	DecisionEnforceTombstone   FileSyncDecision = "enforce_tombstone"
	DecisionPurgeOrphan        FileSyncDecision = "purge_orphan"
)

// DecideFileAction determines the pure reconciliation action given DB state and storage checksums.
func DecideFileAction(
	isTombstoned bool,
	expectedSHA string,
	primaryExists bool,
	primarySHA string,
	secondaryExists bool,
	secondarySHA string,
	archiveHasVersion bool,
) FileSyncDecision {
	if isTombstoned {
		if primaryExists || secondaryExists {
			return DecisionEnforceTombstone
		}
		return DecisionInSync
	}

	primaryValid := primaryExists && primarySHA == expectedSHA
	secondaryValid := secondaryExists && secondarySHA == expectedSHA

	if !primaryValid {
		if secondaryValid || archiveHasVersion {
			return DecisionHealPrimary
		}
		return DecisionMissingEverywhere
	}
	if !secondaryValid {
		return DecisionRepairSecondary
	}
	return DecisionInSync
}

// Engine reconciles metadata and file contents across PostgreSQL, Primary, Secondary, and Archive.
type Engine struct {
	pool    *pgxpool.Pool
	nodes   *service.NodeRegistry
	storage storageclient.Client
	audit   *audit.Logger
	logger  *slog.Logger
	mu      sync.Mutex
}

// New creates a synchronization Engine.
func New(
	pool *pgxpool.Pool,
	nodes *service.NodeRegistry,
	storage storageclient.Client,
	auditLogger *audit.Logger,
	logger *slog.Logger,
) *Engine {
	return &Engine{
		pool:    pool,
		nodes:   nodes,
		storage: storage,
		audit:   auditLogger,
		logger:  logger,
	}
}

// RunSync executes a full synchronization and reconciliation pass and persists a SyncRun report.
func (e *Engine) RunSync(ctx context.Context, triggeredBy *uuid.UUID, triggerType string) (*models.SyncRun, []models.SyncItem, error) {
	if !e.mu.TryLock() {
		return nil, nil, errors.New("a synchronization run is already in progress")
	}
	defer e.mu.Unlock()

	if triggerType == "" {
		triggerType = "manual"
	}

	run := &models.SyncRun{
		ID:          uuid.New(),
		TriggeredBy: triggeredBy,
		TriggerType: triggerType,
		Status:      "running",
		StartedAt:   time.Now().UTC(),
	}

	_, err := e.pool.Exec(ctx, `
		INSERT INTO synchronization_runs (id, triggered_by, trigger_type, status, started_at)
		VALUES ($1, $2, $3, 'running', $4)
	`, run.ID, run.TriggeredBy, run.TriggerType, run.StartedAt)
	if err != nil {
		return nil, nil, fmt.Errorf("create synchronization run: %w", err)
	}

	_, primary, pErr := e.nodes.TargetByRole(ctx, "primary")
	_, secondary, sErr := e.nodes.TargetByRole(ctx, "secondary")
	archiveSrv, archive, aErr := e.nodes.TargetByRole(ctx, "archive")
	if pErr != nil || sErr != nil || aErr != nil {
		return e.finishRun(ctx, run, nil, fmt.Errorf("resolve storage nodes: %v %v %v", pErr, sErr, aErr))
	}

	var items []models.SyncItem
	addItem := func(entityType string, entityID *uuid.UUID, entityName, action, src, dst, status, details string) {
		it := models.SyncItem{
			ID:         uuid.New(),
			RunID:      run.ID,
			EntityType: entityType,
			EntityID:   entityID,
			EntityName: entityName,
			Action:     action,
			SourceNode: src,
			TargetNode: dst,
			Status:     status,
			Details:    details,
			CreatedAt:  time.Now().UTC(),
		}
		items = append(items, it)
		run.TotalItems++
		run.CheckedItems++
		switch status {
		case "repaired":
			run.RepairedItems++
		case "failed":
			run.FailedItems++
		}
		_, _ = e.pool.Exec(ctx, `
			INSERT INTO synchronization_items (id, run_id, entity_type, entity_id, entity_name, action, source_node, target_node, status, details)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		`, it.ID, it.RunID, it.EntityType, it.EntityID, it.EntityName, it.Action, it.SourceNode, it.TargetNode, it.Status, it.Details)
	}

	// Probe node inventories
	primaryObjects, primaryObjErr := e.storage.ListObjects(ctx, primary)
	secondaryObjects, secondaryObjErr := e.storage.ListObjects(ctx, secondary)
	primaryFolders, primaryFldErr := e.storage.ListFolders(ctx, primary)
	secondaryFolders, secondaryFldErr := e.storage.ListFolders(ctx, secondary)
	archiveFolders, archiveFldErr := e.storage.ListFolders(ctx, archive)

	primaryObjMap := indexObjects(primaryObjects)
	secondaryObjMap := indexObjects(secondaryObjects)
	primaryFldMap := indexFolders(primaryFolders)
	secondaryFldMap := indexFolders(secondaryFolders)
	archiveFldMap := indexFolders(archiveFolders)

	// 1. Enforce tombstones (deleted files must not remain or reappear on primary/secondary; archive stays untouched)
	tombRows, err := e.pool.Query(ctx, `
		SELECT file_id, storage_key, original_name, primary_deleted, secondary_deleted
		FROM file_tombstones
	`)
	if err == nil {
		type tombRec struct {
			fileID     uuid.UUID
			storageKey string
			name       string
			primDel    bool
			secDel     bool
		}
		var tombs []tombRec
		for tombRows.Next() {
			var tr tombRec
			if tombRows.Scan(&tr.fileID, &tr.storageKey, &tr.name, &tr.primDel, &tr.secDel) == nil {
				tombs = append(tombs, tr)
			}
		}
		tombRows.Close()

		for _, tr := range tombs {
			repaired := false
			failed := false
			if primaryObjErr == nil {
				if _, exists := primaryObjMap[tr.storageKey]; exists || !tr.primDel {
					if delErr := e.storage.DeleteObject(ctx, primary, tr.storageKey); delErr != nil {
						failed = true
						addItem("tombstone", &tr.fileID, tr.name, "purge_primary_tombstone", "database", "primary", "failed", delErr.Error())
					} else {
						delete(primaryObjMap, tr.storageKey)
						repaired = true
						_, _ = e.pool.Exec(ctx, `UPDATE file_tombstones SET primary_deleted = TRUE, updated_at = NOW() WHERE file_id = $1`, tr.fileID)
					}
				}
			}
			if secondaryObjErr == nil {
				if _, exists := secondaryObjMap[tr.storageKey]; exists || !tr.secDel {
					if delErr := e.storage.DeleteObject(ctx, secondary, tr.storageKey); delErr != nil {
						failed = true
						addItem("tombstone", &tr.fileID, tr.name, "purge_secondary_tombstone", "database", "secondary", "failed", delErr.Error())
					} else {
						delete(secondaryObjMap, tr.storageKey)
						repaired = true
						_, _ = e.pool.Exec(ctx, `UPDATE file_tombstones SET secondary_deleted = TRUE, updated_at = NOW() WHERE file_id = $1`, tr.fileID)
					}
				}
			}
			if !failed {
				if repaired {
					addItem("tombstone", &tr.fileID, tr.name, "enforce_tombstone", "database", "primary,secondary", "repaired", "purged deleted object while preserving archive")
				} else {
					addItem("tombstone", &tr.fileID, tr.name, "verify_tombstone", "database", "primary,secondary", "ok", "deleted object absent from live nodes; archive preserved")
				}
			}
		}
	}

	// 2. Reconcile active folders across Primary, Secondary, and Archive
	activeFolderIDs := make(map[string]bool)
	fldRows, err := e.pool.Query(ctx, `SELECT id, name, parent_id FROM folders WHERE is_deleted = FALSE`)
	if err == nil {
		type fldRec struct {
			id       uuid.UUID
			name     string
			parentID *uuid.UUID
		}
		var folders []fldRec
		for fldRows.Next() {
			var fr fldRec
			if fldRows.Scan(&fr.id, &fr.name, &fr.parentID) == nil {
				folders = append(folders, fr)
				activeFolderIDs[fr.id.String()] = true
			}
		}
		fldRows.Close()

		for _, fr := range folders {
			fidStr := fr.id.String()
			lpath, lpErr := worker.ComputeFolderLogicalPath(ctx, e.pool, fr.id)
			if lpErr != nil {
				lpath = "/" + fr.name
			}
			var pStr string
			if fr.parentID != nil {
				pStr = fr.parentID.String()
			}
			meta := storageclient.FolderMetadata{
				FolderID:    fidStr,
				Name:        fr.name,
				ParentID:    pStr,
				LogicalPath: lpath,
			}
			e.reconcileFolderNode(ctx, primary, "primary", fr.id, fr.name, meta, primaryFldMap, primaryFldErr, addItem)
			e.reconcileFolderNode(ctx, secondary, "secondary", fr.id, fr.name, meta, secondaryFldMap, secondaryFldErr, addItem)
			e.reconcileFolderNode(ctx, archive, "archive", fr.id, fr.name, meta, archiveFldMap, archiveFldErr, addItem)
		}
	}

	// Remove orphan folders from Primary and Secondary only (never remove Archive folder metadata)
	if primaryFldErr == nil {
		for fid, fm := range primaryFldMap {
			if !activeFolderIDs[fid] {
				if delErr := e.storage.DeleteFolder(ctx, primary, fid); delErr != nil {
					addItem("folder", nil, fm.Name, "purge_orphan_folder", "database", "primary", "failed", delErr.Error())
				} else {
					addItem("folder", nil, fm.Name, "purge_orphan_folder", "database", "primary", "repaired", "removed orphan folder from primary")
				}
			}
		}
	}
	if secondaryFldErr == nil {
		for fid, fm := range secondaryFldMap {
			if !activeFolderIDs[fid] {
				if delErr := e.storage.DeleteFolder(ctx, secondary, fid); delErr != nil {
					addItem("folder", nil, fm.Name, "purge_orphan_folder", "database", "secondary", "failed", delErr.Error())
				} else {
					addItem("folder", nil, fm.Name, "purge_orphan_folder", "database", "secondary", "repaired", "removed orphan folder from secondary")
				}
			}
		}
	}

	// 3. Reconcile active live files and checksums
	activeKeys := make(map[string]bool)
	fileRows, err := e.pool.Query(ctx, `
		SELECT f.id, f.folder_id, f.name, f.storage_key, f.sha256_checksum, f.size_bytes, f.current_version,
		       fv.id
		FROM files f
		LEFT JOIN file_versions fv ON fv.file_id = f.id AND fv.version_number = f.current_version
		WHERE f.is_deleted = FALSE
	`)
	if err == nil {
		type fileRec struct {
			id          uuid.UUID
			folderID    uuid.UUID
			name        string
			storageKey  string
			checksum    string
			sizeBytes   int64
			versionNum  int
			curVerID    *uuid.UUID
		}
		var files []fileRec
		for fileRows.Next() {
			var r fileRec
			if fileRows.Scan(&r.id, &r.folderID, &r.name, &r.storageKey, &r.checksum, &r.sizeBytes, &r.versionNum, &r.curVerID) == nil {
				files = append(files, r)
				activeKeys[r.storageKey] = true
			}
		}
		fileRows.Close()

		for _, fr := range files {
			pVer, pVerErr := e.storage.VerifyObject(ctx, primary, fr.storageKey, fr.checksum)
			sVer, sVerErr := e.storage.VerifyObject(ctx, secondary, fr.storageKey, fr.checksum)

			pOK := pVerErr == nil && pVer.Exists && pVer.Valid
			sOK := sVerErr == nil && sVer.Exists && sVer.Valid

			var archOK bool
			if fr.curVerID != nil {
				if aVer, aErr := e.storage.VerifyArchive(ctx, archive, fr.id.String(), fr.curVerID.String(), fr.checksum); aErr == nil && aVer.Exists && aVer.Valid {
					archOK = true
				}
			}

			decision := DecideFileAction(
				false,
				fr.checksum,
				pVerErr == nil && pVer.Exists, func() string { if pVer != nil { return pVer.ActualSHA256 }; return "" }(),
				sVerErr == nil && sVer.Exists, func() string { if sVer != nil { return sVer.ActualSHA256 }; return "" }(),
				archOK,
			)

			switch decision {
			case DecisionInSync:
				_, _ = e.pool.Exec(ctx, `
					UPDATE files SET replication_status = 'replicated', last_replication_error = '', updated_at = NOW()
					WHERE id = $1
				`, fr.id)
				_, _ = e.pool.Exec(ctx, `
					UPDATE replication_tasks SET status = 'completed', last_error = '', completed_at = NOW(), updated_at = NOW()
					WHERE file_id = $1 AND task_type IN ('replicate_file', 'repair_file') AND status IN ('pending', 'failed')
				`, fr.id)
				addItem("file", &fr.id, fr.name, "verify_checksum", "primary", "secondary", "ok", "primary and secondary checksums match "+fr.checksum[:12])

			case DecisionHealPrimary:
				healed := false
				if sOK {
					rc, _, _, gErr := e.storage.GetObject(ctx, secondary, fr.storageKey)
					if gErr == nil {
						_, putErr := e.storage.PutObject(ctx, primary, fr.storageKey, fr.checksum, fr.folderID.String(), fr.name, fr.sizeBytes, rc)
						_ = rc.Close()
						if putErr == nil {
							healed = true
							addItem("file", &fr.id, fr.name, "heal_primary", "secondary", "primary", "repaired", "restored primary from verified secondary replica")
						}
					}
				} else if archOK && fr.curVerID != nil {
					rc, _, _, gErr := e.storage.GetArchive(ctx, archive, fr.id.String(), fr.curVerID.String())
					if gErr == nil {
						_, putErr := e.storage.PutObject(ctx, primary, fr.storageKey, fr.checksum, fr.folderID.String(), fr.name, fr.sizeBytes, rc)
						_ = rc.Close()
						if putErr == nil {
							healed = true
							addItem("file", &fr.id, fr.name, "heal_primary", "archive", "primary", "repaired", "restored primary from verified archive version")
						}
					}
				}
				if !healed {
					addItem("file", &fr.id, fr.name, "heal_primary", "secondary", "primary", "failed", "could not heal primary copy")
				} else {
					pOK = true
					if !sOK {
						e.repairSecondaryFromPrimary(ctx, primary, secondary, fr.id, fr.folderID, fr.name, fr.storageKey, fr.checksum, fr.sizeBytes, addItem)
					}
				}

			case DecisionRepairSecondary:
				e.repairSecondaryFromPrimary(ctx, primary, secondary, fr.id, fr.folderID, fr.name, fr.storageKey, fr.checksum, fr.sizeBytes, addItem)

			case DecisionMissingEverywhere:
				msg := "file missing or checksum invalid on primary, secondary, and archive"
				if pVerErr != nil {
					msg = fmt.Sprintf("primary unreachable (%v) and secondary/archive unavailable", pVerErr)
				}
				_, _ = e.pool.Exec(ctx, `UPDATE files SET replication_status = 'failed', last_replication_error = $2, updated_at = NOW() WHERE id = $1`, fr.id, msg)
				addItem("file", &fr.id, fr.name, "verify_checksum", "primary", "secondary", "failed", msg)
			}

			// Ensure current version is preserved on Archive (without overwriting valid history)
			if pOK && !archOK && fr.curVerID != nil {
				rc, _, _, gErr := e.storage.GetObject(ctx, primary, fr.storageKey)
				if gErr == nil {
					_, putErr := e.storage.PutArchive(ctx, archive, fr.id.String(), fr.curVerID.String(), fr.checksum, fr.name, fr.sizeBytes, rc)
					_ = rc.Close()
					if putErr == nil || errors.Is(putErr, storageclient.ErrArchiveImmutable) {
						_, _ = e.pool.Exec(ctx, `UPDATE file_versions SET archive_verified = TRUE, archive_server_id = $2 WHERE id = $1`, fr.curVerID, archiveSrv.ID)
						_, _ = e.pool.Exec(ctx, `UPDATE files SET archive_status = 'archived', updated_at = NOW() WHERE id = $1`, fr.id)
						addItem("archive", &fr.id, fr.name, "backfill_archive", "primary", "archive", "repaired", "archived missing current version")
					} else {
						addItem("archive", &fr.id, fr.name, "backfill_archive", "primary", "archive", "failed", putErr.Error())
					}
				}
			} else if archOK {
				addItem("archive", &fr.id, fr.name, "verify_archive", "archive", "archive", "ok", "current version verified on archive")
			}
		}
	}

	// 4. Remove orphan live objects on Primary and Secondary (never touch Archive)
	if primaryObjErr == nil {
		for key := range primaryObjMap {
			if !activeKeys[key] {
				if delErr := e.storage.DeleteObject(ctx, primary, key); delErr != nil {
					addItem("file", nil, key, "purge_orphan_object", "database", "primary", "failed", delErr.Error())
				} else {
					addItem("file", nil, key, "purge_orphan_object", "database", "primary", "repaired", "removed orphan live object from primary")
				}
			}
		}
	}
	if secondaryObjErr == nil {
		for key := range secondaryObjMap {
			if !activeKeys[key] {
				if delErr := e.storage.DeleteObject(ctx, secondary, key); delErr != nil {
					addItem("file", nil, key, "purge_orphan_object", "database", "secondary", "failed", delErr.Error())
				} else {
					addItem("file", nil, key, "purge_orphan_object", "database", "secondary", "repaired", "removed orphan live object from secondary")
				}
			}
		}
	}

	return e.finishRun(ctx, run, items, nil)
}

func (e *Engine) reconcileFolderNode(
	ctx context.Context,
	node storageclient.NodeTarget,
	roleName string,
	folderID uuid.UUID,
	name string,
	meta storageclient.FolderMetadata,
	existingMap map[string]storageclient.FolderMetadata,
	listErr error,
	addItem func(string, *uuid.UUID, string, string, string, string, string, string),
) {
	if listErr != nil {
		addItem("folder", &folderID, name, "verify_folder", "database", roleName, "failed", listErr.Error())
		return
	}
	cur, ok := existingMap[folderID.String()]
	if !ok || cur.Name != meta.Name || cur.LogicalPath != meta.LogicalPath || cur.ParentID != meta.ParentID {
		if _, err := e.storage.PutFolder(ctx, node, meta); err != nil {
			addItem("folder", &folderID, name, "repair_folder", "database", roleName, "failed", err.Error())
			return
		}
		addItem("folder", &folderID, name, "repair_folder", "database", roleName, "repaired", "synchronized folder on "+roleName)
		return
	}
	addItem("folder", &folderID, name, "verify_folder", "database", roleName, "ok", "folder verified on "+roleName)
}

func (e *Engine) repairSecondaryFromPrimary(
	ctx context.Context,
	primary, secondary storageclient.NodeTarget,
	fileID, folderID uuid.UUID,
	name, storageKey, checksum string,
	sizeBytes int64,
	addItem func(string, *uuid.UUID, string, string, string, string, string, string),
) {
	rc, _, _, gErr := e.storage.GetObject(ctx, primary, storageKey)
	if gErr != nil {
		_, _ = e.pool.Exec(ctx, `UPDATE files SET replication_status = 'failed', last_replication_error = $2, updated_at = NOW() WHERE id = $1`, fileID, gErr.Error())
		addItem("file", &fileID, name, "repair_secondary", "primary", "secondary", "failed", gErr.Error())
		return
	}
	_, putErr := e.storage.PutObject(ctx, secondary, storageKey, checksum, folderID.String(), name, sizeBytes, rc)
	_ = rc.Close()
	if putErr != nil {
		_, _ = e.pool.Exec(ctx, `UPDATE files SET replication_status = 'failed', last_replication_error = $2, updated_at = NOW() WHERE id = $1`, fileID, putErr.Error())
		addItem("file", &fileID, name, "repair_secondary", "primary", "secondary", "failed", putErr.Error())
		return
	}
	ver, verErr := e.storage.VerifyObject(ctx, secondary, storageKey, checksum)
	if verErr != nil || !ver.Exists || !ver.Valid {
		errMsg := "secondary post-repair checksum verification failed"
		if verErr != nil {
			errMsg = verErr.Error()
		}
		_, _ = e.pool.Exec(ctx, `UPDATE files SET replication_status = 'failed', last_replication_error = $2, updated_at = NOW() WHERE id = $1`, fileID, errMsg)
		addItem("file", &fileID, name, "repair_secondary", "primary", "secondary", "failed", errMsg)
		return
	}
	_, _ = e.pool.Exec(ctx, `UPDATE files SET replication_status = 'replicated', last_replication_error = '', updated_at = NOW() WHERE id = $1`, fileID)
	_, _ = e.pool.Exec(ctx, `
		UPDATE replication_tasks SET status = 'completed', last_error = '', completed_at = NOW(), updated_at = NOW()
		WHERE file_id = $1 AND task_type IN ('replicate_file', 'repair_file') AND status IN ('pending', 'failed')
	`, fileID)
	addItem("file", &fileID, name, "repair_secondary", "primary", "secondary", "repaired", "replicated and verified checksum on secondary")
}

func (e *Engine) finishRun(ctx context.Context, run *models.SyncRun, items []models.SyncItem, fatalErr error) (*models.SyncRun, []models.SyncItem, error) {
	now := time.Now().UTC()
	run.CompletedAt = &now

	if fatalErr != nil {
		run.Status = "failed"
		run.Summary = fatalErr.Error()
	} else if run.FailedItems > 0 {
		if run.CheckedItems > run.FailedItems {
			run.Status = "partial_failure"
		} else {
			run.Status = "failed"
		}
		run.Summary = fmt.Sprintf("Checked %d items: %d repaired, %d failed", run.CheckedItems, run.RepairedItems, run.FailedItems)
	} else {
		run.Status = "completed"
		run.Summary = fmt.Sprintf("Synchronized %d items (%d repaired, 0 failed)", run.CheckedItems, run.RepairedItems)
	}

	_, err := e.pool.Exec(ctx, `
		UPDATE synchronization_runs
		SET status = $2, total_items = $3, checked_items = $4, repaired_items = $5, failed_items = $6, summary = $7, completed_at = $8
		WHERE id = $1
	`, run.ID, run.Status, run.TotalItems, run.CheckedItems, run.RepairedItems, run.FailedItems, run.Summary, run.CompletedAt)
	if err != nil {
		return run, items, err
	}

	_ = e.audit.Record(ctx, audit.Entry{
		UserID:       run.TriggeredBy,
		Username:     "sync-engine",
		Action:       "sync.run",
		ResourceType: "sync_run",
		ResourceID:   &run.ID,
		ResourceName: run.TriggerType,
		Status:       map[bool]string{true: "success", false: "failure"}[run.Status == "completed"],
		Details: map[string]any{
			"status":         run.Status,
			"checked_items":  run.CheckedItems,
			"repaired_items": run.RepairedItems,
			"failed_items":   run.FailedItems,
		},
	})

	return run, items, fatalErr
}

func indexObjects(list []storageclient.ObjectMetadata) map[string]storageclient.ObjectMetadata {
	m := make(map[string]storageclient.ObjectMetadata, len(list))
	for _, item := range list {
		m[item.Key] = item
	}
	return m
}

func indexFolders(list []storageclient.FolderMetadata) map[string]storageclient.FolderMetadata {
	m := make(map[string]storageclient.FolderMetadata, len(list))
	for _, item := range list {
		m[item.FolderID] = item
	}
	return m
}

