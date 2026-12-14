import React, { useCallback, useEffect, useState } from 'react';
import { NavLink, Outlet, useLocation } from 'react-router-dom';
import * as Dialog from '@radix-ui/react-dialog';
import {
  Cloud,
  FolderOpen,
  HardDrive,
  Home,
  Lock,
  RefreshCw,
  ShieldCheck,
  Trash2,
  Users,
} from 'lucide-react';
import { toast } from 'sonner';
import { useAuth } from '../context/AuthContext';
import { api, uploadFileWithProgress } from '../lib/api';
import { cn } from '../lib/utils';
import type { Folder, StorageServer } from '../types/api';
import { Header } from './Header';
import { Sidebar } from './Sidebar';

export interface LayoutOutletContext {
  syncEpoch: number;
  openNewFolderModal: () => void;
  openUploadModal: (defaultFolderId?: string) => void;
}

export function Layout() {
  const { isAdmin } = useAuth();
  const location = useLocation();
  const isRecycleBin = location.pathname === '/files' && new URLSearchParams(location.search).get('deleted') === '1';
  const [mobileOpen, setMobileOpen] = useState(false);
  const [syncEpoch, setSyncEpoch] = useState(0);
  const [usedBytes, setUsedBytes] = useState(0);
  const [servers, setServers] = useState<StorageServer[]>([]);

  const [newFolderOpen, setNewFolderOpen] = useState(false);
  const [folderName, setFolderName] = useState('');
  const [creatingFolder, setCreatingFolder] = useState(false);

  const [uploadOpen, setUploadOpen] = useState(false);
  const [allFolders, setAllFolders] = useState<Folder[]>([]);
  const [targetFolderId, setTargetFolderId] = useState('');
  const [selectedFile, setSelectedFile] = useState<File | null>(null);
  const [uploadProgress, setUploadProgress] = useState(0);
  const [uploading, setUploading] = useState(false);

  const loadMeta = useCallback(async () => {
    try {
      const dash = await api.dashboard();
      setUsedBytes(dash.total_storage_bytes ?? 0);
      setServers(dash.storage_servers ?? []);
    } catch {
      // silent background refresh failure
    }
  }, []);

  useEffect(() => {
    void loadMeta();
  }, [loadMeta, syncEpoch]);

  const openUploadModal = async (defaultFolderId?: string) => {
    setUploadOpen(true);
    setSelectedFile(null);
    setUploadProgress(0);
    try {
      const res = await api.listFolders({ all: true });
      const list = res.folders ?? [];
      setAllFolders(list);
      if (defaultFolderId) {
        setTargetFolderId(defaultFolderId);
      } else if (list.length > 0) {
        setTargetFolderId(list[0].id);
      }
    } catch {
      setAllFolders([]);
    }
  };

  const handleCreateFolder = async (e: React.FormEvent) => {
    e.preventDefault();
    setCreatingFolder(true);
    try {
      const res = await api.createFolder({ name: folderName });
      toast.success(`Folder "${res.folder.name}" created across all 3 storage nodes`);
      setFolderName('');
      setNewFolderOpen(false);
      setSyncEpoch((n) => n + 1);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed creating folder');
    } finally {
      setCreatingFolder(false);
    }
  };

  const handleQuickUpload = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!targetFolderId || !selectedFile) return;
    setUploading(true);
    try {
      const res = await uploadFileWithProgress(targetFolderId, selectedFile, setUploadProgress);
      toast.success(`Uploaded "${res.file.name}" (${res.file.replication_status})`);
      setUploadOpen(false);
      setSyncEpoch((n) => n + 1);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Upload failed');
    } finally {
      setUploading(false);
    }
  };

  const railItems = [
    { to: '/dashboard', label: 'Home', icon: Home, adminOnly: false, recycle: false },
    { to: '/files', label: 'Files', icon: FolderOpen, adminOnly: false, recycle: false },
    { to: '/sync', label: 'Sync', icon: RefreshCw, adminOnly: false, recycle: false },
    { to: '/storage', label: 'Storage', icon: HardDrive, adminOnly: false, recycle: false },
    { to: '/files?deleted=1', label: 'Bin', icon: Trash2, adminOnly: false, recycle: true },
    { to: '/permissions', label: 'Perms', icon: Lock, adminOnly: true, recycle: false },
    { to: '/users', label: 'Users', icon: Users, adminOnly: true, recycle: false },
    { to: '/audit-logs', label: 'Audit', icon: ShieldCheck, adminOnly: true, recycle: false },
  ];

  return (
    <div className="flex h-screen flex-col overflow-hidden bg-[#F5F5F5] text-[#242424]">
      <Header
        onMenuClick={() => setMobileOpen(true)}
        onSyncComplete={() => setSyncEpoch((n) => n + 1)}
        onNewFolder={() => setNewFolderOpen(true)}
        onUploadFile={() => void openUploadModal()}
      />

      <div className="flex flex-1 overflow-hidden">
        {/* Far-left Microsoft Teams / OneDrive slim app rail */}
        <aside className="hidden w-16 shrink-0 flex-col items-center gap-1 border-r border-[#E1DFDD] bg-[#EBEBEB] py-2 md:flex">
          {railItems
            .filter((item) => !item.adminOnly || isAdmin)
            .map((item) => {
              const Icon = item.icon;
              return (
                <NavLink
                  key={item.to}
                  to={item.to}
                  className={({ isActive }) => {
                    const active = item.recycle
                      ? isRecycleBin
                      : item.to === '/files'
                      ? isActive && !isRecycleBin
                      : isActive;
                    return cn(
                      'relative flex w-full flex-col items-center justify-center gap-0.5 py-2 text-[10px] font-medium transition-colors',
                      active
                        ? 'text-[#5B5FC7] before:absolute before:left-0 before:top-1.5 before:bottom-1.5 before:w-[3px] before:rounded-r before:bg-[#5B5FC7]'
                        : 'text-[#616161] hover:bg-[#E0E0E0] hover:text-[#242424]'
                    );
                  }}
                >
                  <Icon className="h-[18px] w-[18px]" />
                  <span>{item.label}</span>
                </NavLink>
              );
            })}
          <div className="mt-auto pb-2">
            <NavLink
              to="/storage"
              title="Distributed Cloud Storage"
              className="flex flex-col items-center gap-0.5 text-[10px] text-[#0078D4]"
            >
              <Cloud className="h-5 w-5" />
              <span>3 Nodes</span>
            </NavLink>
          </div>
        </aside>

        {/* Mobile-only navigation drawer */}
        {mobileOpen && (
          <Sidebar
            mobileOpen={mobileOpen}
            onClose={() => setMobileOpen(false)}
            onNewFolder={() => setNewFolderOpen(true)}
            onUploadFile={() => void openUploadModal()}
            usedBytes={usedBytes}
            servers={servers}
          />
        )}

        {/* Pure White Main Workspace Sheet */}
        <main className="flex-1 overflow-y-auto border-t border-[#E1DFDD] bg-white px-5 py-5 sm:px-8 sm:py-6">
          <div className="mx-auto max-w-7xl">
            <Outlet
              context={{
                syncEpoch,
                openNewFolderModal: () => setNewFolderOpen(true),
                openUploadModal: (fid?: string) => void openUploadModal(fid),
              }}
            />
          </div>
        </main>
      </div>

      {/* Global New Folder Dialog */}
      <Dialog.Root open={newFolderOpen} onOpenChange={setNewFolderOpen}>
        <Dialog.Portal>
          <Dialog.Overlay className="fixed inset-0 z-50 bg-black/30" />
          <Dialog.Content className="fixed left-1/2 top-1/2 z-50 w-full max-w-md -translate-x-1/2 -translate-y-1/2 rounded-xl border border-[#E1DFDD] bg-white p-6 text-[#242424] shadow-2xl">
            <Dialog.Title className="text-base font-semibold">Create a folder</Dialog.Title>
            <Dialog.Description className="mt-1 text-xs text-[#616161]">
              Creates the folder in PostgreSQL and provisions it on Primary, Secondary, and Archive nodes.
            </Dialog.Description>
            <form onSubmit={(e) => void handleCreateFolder(e)} className="mt-4 space-y-5">
              <input
                type="text"
                required
                autoFocus
                value={folderName}
                onChange={(e) => setFolderName(e.target.value)}
                placeholder="Private folder"
                className="w-full rounded-md border border-[#C8C6C4] bg-white px-3.5 py-2 text-sm text-[#242424] placeholder-[#707070] focus:border-[#5B5FC7] focus:outline-none"
              />
              <div className="flex justify-end gap-2">
                <button
                  type="button"
                  onClick={() => setNewFolderOpen(false)}
                  className="rounded-md border border-[#D1D1D1] px-4 py-2 text-xs font-medium text-[#242424] hover:bg-[#F5F5F5]"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={creatingFolder}
                  className="rounded-md bg-[#5B5FC7] px-5 py-2 text-xs font-medium text-white hover:bg-[#4F52B2] disabled:opacity-50"
                >
                  {creatingFolder ? 'Creating...' : 'Create'}
                </button>
              </div>
            </form>
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>

      {/* Global Quick Upload Dialog */}
      <Dialog.Root open={uploadOpen} onOpenChange={setUploadOpen}>
        <Dialog.Portal>
          <Dialog.Overlay className="fixed inset-0 z-50 bg-black/30" />
          <Dialog.Content className="fixed left-1/2 top-1/2 z-50 w-full max-w-md -translate-x-1/2 -translate-y-1/2 rounded-xl border border-[#E1DFDD] bg-white p-6 text-[#242424] shadow-2xl">
            <Dialog.Title className="text-base font-semibold">Upload file</Dialog.Title>
            <form onSubmit={(e) => void handleQuickUpload(e)} className="mt-4 space-y-4">
              <div>
                <label className="block text-xs font-medium text-[#424242]">Destination folder</label>
                <select
                  required
                  value={targetFolderId}
                  onChange={(e) => setTargetFolderId(e.target.value)}
                  className="mt-1.5 w-full rounded-md border border-[#C8C6C4] bg-white px-3 py-2 text-sm text-[#242424] focus:border-[#5B5FC7] focus:outline-none"
                >
                  {allFolders.length === 0 ? (
                    <option value="">No folders available — create one first</option>
                  ) : (
                    allFolders.map((f) => (
                      <option key={f.id} value={f.id}>
                        {f.name}
                      </option>
                    ))
                  )}
                </select>
              </div>
              <div>
                <label className="block text-xs font-medium text-[#424242]">File</label>
                <input
                  type="file"
                  required
                  onChange={(e) => setSelectedFile(e.target.files?.[0] ?? null)}
                  className="mt-1.5 w-full rounded-md border border-[#C8C6C4] bg-white px-3 py-2 text-sm text-[#242424] file:mr-3 file:rounded file:border-0 file:bg-[#F2F3FC] file:px-3 file:py-1 file:text-xs file:font-medium file:text-[#4F52B2]"
                />
              </div>
              {uploading && (
                <div className="space-y-1">
                  <div className="flex justify-between text-xs text-[#616161]">
                    <span>Uploading to Primary...</span>
                    <span>{uploadProgress}%</span>
                  </div>
                  <div className="h-1.5 w-full overflow-hidden rounded-full bg-[#EDEBE9]">
                    <div className="h-full bg-[#5B5FC7]" style={{ width: `${uploadProgress}%` }} />
                  </div>
                </div>
              )}
              <div className="flex justify-end gap-2 pt-2">
                <button
                  type="button"
                  onClick={() => setUploadOpen(false)}
                  className="rounded-md border border-[#D1D1D1] px-4 py-2 text-xs font-medium text-[#242424] hover:bg-[#F5F5F5]"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={uploading || !targetFolderId || !selectedFile}
                  className="rounded-md bg-[#5B5FC7] px-5 py-2 text-xs font-medium text-white hover:bg-[#4F52B2] disabled:opacity-50"
                >
                  {uploading ? 'Uploading...' : 'Upload'}
                </button>
              </div>
            </form>
          </Dialog.Content>
        </Dialog.Portal>
      </Dialog.Root>
    </div>
  );
}
