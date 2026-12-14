import React, { useState } from 'react';
import { Link } from 'react-router-dom';
import * as Dialog from '@radix-ui/react-dialog';
import * as DropdownMenu from '@radix-ui/react-dropdown-menu';
import {
  ArrowDown,
  ArrowUp,
  Download,
  Folder as FolderIcon,
  FolderInput,
  History,
  MoreVertical,
  Pencil,
  Trash2,
  Users,
} from 'lucide-react';
import { toast } from 'sonner';
import { ConfirmDialog } from './ConfirmDialog';
import { FileIcon } from './FileIcon';
import { StatusBadge } from './StatusBadge';
import { api } from '../lib/api';
import { formatBytes, formatDateTime, shortHash } from '../lib/format';
import type { FileRecord, Folder } from '../types/api';

interface FileBrowserProps {
  folders: Folder[];
  files: FileRecord[];
  allFolders: Folder[];
  viewMode?: 'list' | 'grid';
  canWrite?: boolean;
  canDelete?: boolean;
  onRefresh: () => void | Promise<void>;
}

type SortKey = 'name' | 'size' | 'updated';

export function FileBrowser({
  folders,
  files,
  allFolders,
  viewMode = 'list',
  canWrite = true,
  canDelete = true,
  onRefresh,
}: FileBrowserProps) {
  const [sortBy, setSortBy] = useState<SortKey>('name');
  const [sortAsc, setSortAsc] = useState(true);

  const [renameTarget, setRenameTarget] = useState<{ kind: 'folder' | 'file'; id: string; name: string } | null>(null);
  const [renameValue, setRenameValue] = useState('');
  const [moveTarget, setMoveTarget] = useState<{
    kind: 'folder' | 'file';
    id: string;
    name: string;
    currentFolderId?: string | null;
  } | null>(null);
  const [moveDestId, setMoveDestId] = useState('');
  const [deleteTarget, setDeleteTarget] = useState<{ kind: 'folder' | 'file'; id: string; name: string } | null>(null);
  const [busy, setBusy] = useState(false);

  const toggleSort = (key: SortKey) => {
    if (sortBy === key) {
      setSortAsc(!sortAsc);
    } else {
      setSortBy(key);
      setSortAsc(key === 'name');
    }
  };

  const sortedFolders = [...folders].sort((a, b) => {
    const cmp =
      sortBy === 'updated'
        ? a.updated_at.localeCompare(b.updated_at)
        : a.name.localeCompare(b.name);
    return sortAsc ? cmp : -cmp;
  });

  const sortedFiles = [...files].sort((a, b) => {
    let cmp = 0;
    if (sortBy === 'size') cmp = a.size_bytes - b.size_bytes;
    else if (sortBy === 'updated') cmp = a.updated_at.localeCompare(b.updated_at);
    else cmp = a.name.localeCompare(b.name);
    return sortAsc ? cmp : -cmp;
  });

  const handleRenameSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!renameTarget) return;
    setBusy(true);
    try {
      if (renameTarget.kind === 'folder') {
        await api.updateFolder(renameTarget.id, { name: renameValue });
      } else {
        await api.updateFile(renameTarget.id, { name: renameValue });
      }
      toast.success(`Renamed to "${renameValue}"`);
      setRenameTarget(null);
      await onRefresh();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Rename failed');
    } finally {
      setBusy(false);
    }
  };

  const handleMoveSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!moveTarget) return;
    setBusy(true);
    try {
      if (moveTarget.kind === 'folder') {
        if (moveDestId === 'ROOT') {
          await api.updateFolder(moveTarget.id, { move_to_root: true });
        } else {
          await api.updateFolder(moveTarget.id, { parent_id: moveDestId });
        }
      } else {
        await api.updateFile(moveTarget.id, { folder_id: moveDestId });
      }
      toast.success(`Moved "${moveTarget.name}"`);
      setMoveTarget(null);
      await onRefresh();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Move failed');
    } finally {
      setBusy(false);
    }
  };

  const handleDeleteConfirm = async () => {
    if (!deleteTarget) return;
    setBusy(true);
    try {
      if (deleteTarget.kind === 'folder') {
        await api.deleteFolder(deleteTarget.id);
        toast.success(`Folder "${deleteTarget.name}" deleted`);
      } else {
        await api.deleteFile(deleteTarget.id);
        toast.success(`"${deleteTarget.name}" moved to Recycle bin / Archive`);
      }
      setDeleteTarget(null);
      await onRefresh();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Delete failed');
    } finally {
      setBusy(false);
    }
  };

  const renderFolderMenu = (fld: Folder) => (
    <DropdownMenu.Root>
      <DropdownMenu.Trigger asChild>
        <button
          type="button"
          className="rounded p-1.5 text-[#616161] hover:bg-[#EAEAEA] hover:text-[#242424]"
          aria-label={`Actions for ${fld.name}`}
        >
          <MoreVertical className="h-4 w-4" />
        </button>
      </DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content
          align="end"
          className="z-50 min-w-[175px] rounded-lg border border-[#E1DFDD] bg-white p-1.5 text-[#242424] shadow-xl"
        >
          {canWrite && (
            <>
              <DropdownMenu.Item
                onSelect={() => {
                  setRenameTarget({ kind: 'folder', id: fld.id, name: fld.name });
                  setRenameValue(fld.name);
                }}
                className="flex cursor-pointer items-center gap-2.5 rounded-md px-3 py-2 text-xs font-medium outline-none hover:bg-[#F5F5F5]"
              >
                <Pencil className="h-3.5 w-3.5 text-[#616161]" /> Rename
              </DropdownMenu.Item>
              <DropdownMenu.Item
                onSelect={() => {
                  setMoveTarget({
                    kind: 'folder',
                    id: fld.id,
                    name: fld.name,
                    currentFolderId: fld.parent_id ?? null,
                  });
                  setMoveDestId('ROOT');
                }}
                className="flex cursor-pointer items-center gap-2.5 rounded-md px-3 py-2 text-xs font-medium outline-none hover:bg-[#F5F5F5]"
              >
                <FolderInput className="h-3.5 w-3.5 text-[#616161]" /> Move to
              </DropdownMenu.Item>
            </>
          )}
          {canDelete && (
            <DropdownMenu.Item
              onSelect={() => setDeleteTarget({ kind: 'folder', id: fld.id, name: fld.name })}
              className="flex cursor-pointer items-center gap-2.5 rounded-md px-3 py-2 text-xs font-medium text-rose-600 outline-none hover:bg-rose-50"
            >
              <Trash2 className="h-3.5 w-3.5" /> Delete
            </DropdownMenu.Item>
          )}
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  );

  const renderFileMenu = (file: FileRecord) => (
    <DropdownMenu.Root>
      <DropdownMenu.Trigger asChild>
        <button
          type="button"
          className="rounded p-1.5 text-[#616161] hover:bg-[#EAEAEA] hover:text-[#242424]"
          aria-label={`Actions for ${file.name}`}
        >
          <MoreVertical className="h-4 w-4" />
        </button>
      </DropdownMenu.Trigger>
      <DropdownMenu.Portal>
        <DropdownMenu.Content
          align="end"
          className="z-50 min-w-[185px] rounded-lg border border-[#E1DFDD] bg-white p-1.5 text-[#242424] shadow-xl"
        >
          {!file.is_deleted && (
            <DropdownMenu.Item asChild>
              <a
                href={api.downloadFileUrl(file.id)}
                className="flex cursor-pointer items-center gap-2.5 rounded-md px-3 py-2 text-xs font-medium outline-none hover:bg-[#F5F5F5]"
              >
                <Download className="h-3.5 w-3.5 text-[#616161]" /> Download
              </a>
            </DropdownMenu.Item>
          )}
          <DropdownMenu.Item asChild>
            <Link
              to={`/files/${file.id}/versions`}
              className="flex cursor-pointer items-center gap-2.5 rounded-md px-3 py-2 text-xs font-medium outline-none hover:bg-[#F5F5F5]"
            >
              <History className="h-3.5 w-3.5 text-[#616161]" /> Version history
            </Link>
          </DropdownMenu.Item>
          {!file.is_deleted && canWrite && (
            <>
              <DropdownMenu.Item
                onSelect={() => {
                  setRenameTarget({ kind: 'file', id: file.id, name: file.name });
                  setRenameValue(file.name);
                }}
                className="flex cursor-pointer items-center gap-2.5 rounded-md px-3 py-2 text-xs font-medium outline-none hover:bg-[#F5F5F5]"
              >
                <Pencil className="h-3.5 w-3.5 text-[#616161]" /> Rename
              </DropdownMenu.Item>
              <DropdownMenu.Item
                onSelect={() => {
                  setMoveTarget({
                    kind: 'file',
                    id: file.id,
                    name: file.name,
                    currentFolderId: file.folder_id,
                  });
                  const other = allFolders.find((f) => f.id !== file.folder_id);
                  setMoveDestId(other?.id ?? file.folder_id);
                }}
                className="flex cursor-pointer items-center gap-2.5 rounded-md px-3 py-2 text-xs font-medium outline-none hover:bg-[#F5F5F5]"
              >
                <FolderInput className="h-3.5 w-3.5 text-[#616161]" /> Move to
              </DropdownMenu.Item>
            </>
          )}
          {!file.is_deleted && canDelete && (
            <DropdownMenu.Item
              onSelect={() => setDeleteTarget({ kind: 'file', id: file.id, name: file.name })}
              className="flex cursor-pointer items-center gap-2.5 rounded-md px-3 py-2 text-xs font-medium text-rose-600 outline-none hover:bg-rose-50"
            >
              <Trash2 className="h-3.5 w-3.5" /> Delete (keep archive)
            </DropdownMenu.Item>
          )}
        </DropdownMenu.Content>
      </DropdownMenu.Portal>
    </DropdownMenu.Root>
  );

  const SortIndicator = ({ col }: { col: SortKey }) => {
    if (sortBy !== col) return null;
    return sortAsc ? (
      <ArrowUp className="h-3.5 w-3.5 text-[#5B5FC7]" />
    ) : (
      <ArrowDown className="h-3.5 w-3.5 text-[#5B5FC7]" />
    );
  };

  if (sortedFolders.length === 0 && sortedFiles.length === 0) {
    return (
      <div className="rounded-xl border border-dashed border-[#D1D1D1] bg-[#FAFAFA] px-6 py-16 text-center">
        <FolderIcon className="mx-auto h-11 w-11 text-[#C8C6C4]" />
        <p className="mt-3 text-sm font-semibold text-[#242424]">This folder is empty</p>
        <p className="mt-1 text-xs text-[#616161]">
          Use <span className="font-medium text-[#5B5FC7]">+ Create or upload</span> or drag files here.
        </p>
      </div>
    );
  }

  return (
    <>
      {viewMode === 'grid' ? (
        <div className="space-y-6">
          {sortedFolders.length > 0 && (
            <div>
              <h3 className="mb-3 text-xs font-semibold uppercase tracking-wider text-[#616161]">
                Folders
              </h3>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4">
                {sortedFolders.map((fld) => (
                  <div
                    key={fld.id}
                    className="flex items-center justify-between rounded-xl border border-[#E1DFDD] bg-white px-4 py-3 shadow-xs transition hover:bg-[#FAFAFA] hover:shadow-sm"
                  >
                    <Link
                      to={`/folders/${fld.id}`}
                      className="flex min-w-0 flex-1 items-center gap-3"
                    >
                      <FolderIcon className="h-5 w-5 shrink-0 fill-[#FFB900] text-[#E79E00]" />
                      <div className="min-w-0">
                        <div className="truncate text-sm font-medium text-[#242424]">{fld.name}</div>
                        <div className="truncate text-[11px] text-[#707070]">
                          {fld.owner_username || 'system'}
                        </div>
                      </div>
                    </Link>
                    {renderFolderMenu(fld)}
                  </div>
                ))}
              </div>
            </div>
          )}

          {sortedFiles.length > 0 && (
            <div>
              <h3 className="mb-3 text-xs font-semibold uppercase tracking-wider text-[#616161]">
                Files
              </h3>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 md:grid-cols-3 lg:grid-cols-4">
                {sortedFiles.map((file) => (
                  <div
                    key={file.id}
                    className="flex flex-col justify-between rounded-xl border border-[#E1DFDD] bg-white p-4 shadow-xs transition hover:shadow-md"
                  >
                    <div className="flex items-start justify-between gap-2">
                      <div className="flex min-w-0 items-center gap-2.5">
                        <FileIcon mimeType={file.mime_type} filename={file.name} />
                        <span className="truncate text-sm font-medium text-[#242424]" title={file.name}>
                          {file.name}
                        </span>
                      </div>
                      {renderFileMenu(file)}
                    </div>
                    <div className="my-4 flex h-20 items-center justify-center rounded-lg border border-[#EDEBE9] bg-[#FAFAFA]">
                      <FileIcon mimeType={file.mime_type} filename={file.name} className="h-9 w-9" />
                    </div>
                    <div className="flex items-center justify-between text-xs text-[#616161]">
                      <span>{formatBytes(file.size_bytes)} · v{file.current_version}</span>
                      <StatusBadge status={file.replication_status} />
                    </div>
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>
      ) : (
        <div className="overflow-x-auto rounded-xl border border-[#E1DFDD] bg-white">
          <table className="min-w-full text-sm">
            <thead>
              <tr className="border-b border-[#EDEBE9] text-left text-xs font-medium text-[#616161]">
                <th className="px-4 py-3">
                  <button
                    type="button"
                    onClick={() => toggleSort('name')}
                    className="inline-flex items-center gap-1.5 hover:text-[#242424]"
                  >
                    Name <SortIndicator col="name" />
                  </button>
                </th>
                <th className="px-4 py-3">
                  <button
                    type="button"
                    onClick={() => toggleSort('updated')}
                    className="inline-flex items-center gap-1.5 hover:text-[#242424]"
                  >
                    Modified <SortIndicator col="updated" />
                  </button>
                </th>
                <th className="hidden px-4 py-3 md:table-cell">Owner</th>
                <th className="px-4 py-3">Sync & Archive</th>
                <th className="px-4 py-3 text-right">
                  <button
                    type="button"
                    onClick={() => toggleSort('size')}
                    className="inline-flex items-center gap-1.5 hover:text-[#242424]"
                  >
                    File size <SortIndicator col="size" />
                  </button>
                </th>
                <th className="px-2 py-3 text-right" />
              </tr>
            </thead>
            <tbody className="divide-y divide-[#EDEBE9]">
              {sortedFolders.map((fld) => (
                <tr key={fld.id} className="group transition hover:bg-[#F5F5F5]">
                  <td className="px-4 py-2.5">
                    <Link
                      to={`/folders/${fld.id}`}
                      className="flex items-center gap-3 font-medium text-[#242424] hover:text-[#4F52B2]"
                    >
                      <FolderIcon className="h-5 w-5 shrink-0 fill-[#FFB900] text-[#E79E00]" />
                      <span className="truncate">{fld.name}</span>
                      {fld.department_name && (
                        <span title={fld.department_name} className="inline-flex">
                          <Users className="h-3.5 w-3.5 shrink-0 text-[#707070]" />
                        </span>
                      )}
                    </Link>
                  </td>
                  <td className="px-4 py-2.5 text-xs text-[#616161]">{formatDateTime(fld.updated_at)}</td>
                  <td className="hidden px-4 py-2.5 text-xs text-[#616161] md:table-cell">
                    {fld.owner_username || 'system'}
                  </td>
                  <td className="px-4 py-2.5">
                    <StatusBadge status="replicated" label="3-Node Synced" />
                  </td>
                  <td className="px-4 py-2.5 text-right text-xs text-[#616161]">—</td>
                  <td className="px-2 py-2.5 text-right">{renderFolderMenu(fld)}</td>
                </tr>
              ))}

              {sortedFiles.map((file) => (
                <tr key={file.id} className="group transition hover:bg-[#F5F5F5]">
                  <td className="px-4 py-2.5">
                    <div className="flex items-center gap-3">
                      <FileIcon mimeType={file.mime_type} filename={file.name} className="h-5 w-5 shrink-0" />
                      <div className="min-w-0">
                        <div className="flex items-center gap-2">
                          <span className="truncate font-medium text-[#242424]">{file.name}</span>
                          {file.is_deleted && (
                            <span className="rounded bg-rose-50 px-1.5 py-0.5 text-[10px] font-medium text-rose-700">
                              Recycle bin (Archive preserved)
                            </span>
                          )}
                        </div>
                        <div
                          className="font-mono text-[11px] text-[#707070]"
                          title={file.sha256_checksum}
                        >
                          v{file.current_version} · {shortHash(file.sha256_checksum)}
                        </div>
                      </div>
                    </div>
                  </td>
                  <td className="px-4 py-2.5 text-xs text-[#616161]">{formatDateTime(file.updated_at)}</td>
                  <td className="hidden px-4 py-2.5 text-xs text-[#616161] md:table-cell">
                    {file.owner_username || '—'}
                  </td>
                  <td className="px-4 py-2.5">
                    <div className="flex flex-wrap gap-1.5">
                      <StatusBadge status={file.replication_status} label={`Replica: ${file.replication_status}`} />
                      <StatusBadge status={file.archive_status} label={`Archive: ${file.archive_status}`} />
                    </div>
                    {file.last_replication_error && (
                      <div className="mt-1 max-w-xs truncate text-[11px] text-rose-600" title={file.last_replication_error}>
                        {file.last_replication_error}
                      </div>
                    )}
                  </td>
                  <td className="px-4 py-2.5 text-right text-xs font-medium text-[#424242]">
                    {formatBytes(file.size_bytes)}
                  </td>
                  <td className="px-2 py-2.5 text-right">
                    <div className="inline-flex items-center gap-1">
                      {!file.is_deleted && (
                        <a
                          href={api.downloadFileUrl(file.id)}
                          title="Download"
                          className="hidden rounded p-1.5 text-[#616161] hover:bg-[#EAEAEA] hover:text-[#242424] group-hover:inline-flex"
                        >
                          <Download className="h-4 w-4" />
                        </a>
                      )}
                      <Link
                        to={`/files/${file.id}/versions`}
                        title="Version history"
                        className="hidden rounded p-1.5 text-[#616161] hover:bg-[#EAEAEA] hover:text-[#242424] group-hover:inline-flex"
                      >
                        <History className="h-4 w-4" />
                      </Link>
                      {renderFileMenu(file)}
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {/* Rename Dialog */}
      <Dialog.Root open={Boolean(renameTarget)} onOpenChange={(o) => !o && setRenameTarget(null)}>
        <Dialog.Portal>
          <Dialog.Overlay className="fixed inset-0 z-50 bg-black/30" />
          <Dialog.Content className="fixed left-1/2 top-1/2 z-50 w-full max-w-md -translate-x-1/2 -translate-y-1/2 rounded-xl border border-[#E1DFDD] bg-white p-6 text-[#242424] shadow-2xl">
            <Dialog.Title className="text-base font-semibold">Rename {renameTarget?.kind}</Dialog.Title>
            <form onSubmit={(e) => void handleRenameSubmit(e)} className="mt-4 space-y-4">
              <input
                type="text"
                required
                autoFocus
                value={renameValue}
                onChange={(e) => setRenameValue(e.target.value)}
                className="w-full rounded-md border border-[#C8C6C4] bg-white px-3.5 py-2 text-sm text-[#242424] focus:border-[#5B5FC7] focus:outline-none"
              />
              <div className="flex justify-end gap-2">
                <button
                  type="button"
                  onClick={() => setRenameTarget(null)}
                  className="rounded-md border border-[#D1D1D1] px-4 py-2 text-xs font-medium text-[#242424] hover:bg-[#F5F5F5]"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={busy}
                  className="rounded-md bg-[#5B5FC7] px-5 py-2 text-xs font-medium text-white hover:bg-[#4F52B2] disabled:opacity-50"
                >
                  Save
                </button>
              </div>
            </form>
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>

      {/* Move Dialog */}
      <Dialog.Root open={Boolean(moveTarget)} onOpenChange={(o) => !o && setMoveTarget(null)}>
        <Dialog.Portal>
          <Dialog.Overlay className="fixed inset-0 z-50 bg-black/30" />
          <Dialog.Content className="fixed left-1/2 top-1/2 z-50 w-full max-w-md -translate-x-1/2 -translate-y-1/2 rounded-xl border border-[#E1DFDD] bg-white p-6 text-[#242424] shadow-2xl">
            <Dialog.Title className="text-base font-semibold">Move "{moveTarget?.name}"</Dialog.Title>
            <form onSubmit={(e) => void handleMoveSubmit(e)} className="mt-4 space-y-4">
              <select
                value={moveDestId}
                onChange={(e) => setMoveDestId(e.target.value)}
                className="w-full rounded-md border border-[#C8C6C4] bg-white px-3.5 py-2 text-sm text-[#242424] focus:border-[#5B5FC7] focus:outline-none"
              >
                {moveTarget?.kind === 'folder' && <option value="ROOT">/ (My files Root)</option>}
                {allFolders
                  .filter((f) => f.id !== moveTarget?.id)
                  .map((f) => (
                    <option key={f.id} value={f.id}>
                      {f.name}
                    </option>
                  ))}
              </select>
              <div className="flex justify-end gap-2">
                <button
                  type="button"
                  onClick={() => setMoveTarget(null)}
                  className="rounded-md border border-[#D1D1D1] px-4 py-2 text-xs font-medium text-[#242424] hover:bg-[#F5F5F5]"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={busy}
                  className="rounded-md bg-[#5B5FC7] px-5 py-2 text-xs font-medium text-white hover:bg-[#4F52B2] disabled:opacity-50"
                >
                  Move here
                </button>
              </div>
            </form>
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>

      {/* Delete Confirmation */}
      <ConfirmDialog
        open={Boolean(deleteTarget)}
        onOpenChange={(o) => !o && setDeleteTarget(null)}
        danger
        busy={busy}
        confirmLabel="Delete"
        title={`Delete ${deleteTarget?.kind} "${deleteTarget?.name}"?`}
        description={
          deleteTarget?.kind === 'file'
            ? 'The active copy will be removed from Primary and Secondary storage. Historical versions remain safely preserved on Archive storage.'
            : 'Empty folders will be removed from Primary and Secondary storage.'
        }
        onConfirm={handleDeleteConfirm}
      />
    </>
  );
}
