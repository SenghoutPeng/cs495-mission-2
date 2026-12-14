import { NavLink, useLocation } from 'react-router-dom';
import * as DropdownMenu from '@radix-ui/react-dropdown-menu';
import {
  Cloud,
  FileUp,
  FolderOpen,
  FolderPlus,
  HardDrive,
  Home,
  Lock,
  Plus,
  RefreshCw,
  ShieldCheck,
  Trash2,
  Users,
} from 'lucide-react';
import { useAuth } from '../context/AuthContext';
import { formatBytes } from '../lib/format';
import { cn } from '../lib/utils';
import type { StorageServer } from '../types/api';

interface SidebarProps {
  mobileOpen: boolean;
  onClose: () => void;
  onNewFolder: () => void;
  onUploadFile: () => void;
  usedBytes: number;
  servers: StorageServer[];
}

export function Sidebar({
  mobileOpen,
  onClose,
  onNewFolder,
  onUploadFile,
  usedBytes,
  servers,
}: SidebarProps) {
  const { isAdmin } = useAuth();
  const location = useLocation();

  const isRecycleBin = location.pathname === '/files' && new URLSearchParams(location.search).get('deleted') === '1';

  const navLinkClass = (isActive: boolean) =>
    cn(
      'flex items-center gap-3 rounded-md px-3 py-2 text-[13px] transition-colors',
      isActive
        ? 'border-l-[3px] border-[#5B5FC7] bg-white font-semibold text-[#242424] shadow-[0_1px_2px_rgba(0,0,0,0.04)]'
        : 'text-[#424242] hover:bg-[#EAEAEA]'
    );

  const content = (
    <div className="flex h-full w-60 flex-col bg-[#F5F5F5] px-3 pb-4 pt-4">
      <div className="px-2 pb-3 text-lg font-semibold tracking-tight text-[#242424]">
        OneDrive
      </div>

      {/* Prominent Indigo "+ Create or upload" Button matching OneDrive screenshot */}
      <div className="mb-4">
        <DropdownMenu.Root>
          <DropdownMenu.Trigger asChild>
            <button
              type="button"
              className="flex w-full items-center justify-center gap-2 rounded-md bg-[#5B5FC7] px-4 py-2 text-sm font-medium text-white shadow-sm transition hover:bg-[#4F52B2]"
            >
              <Plus className="h-4 w-4" />
              <span>Create or upload</span>
            </button>
          </DropdownMenu.Trigger>
          <DropdownMenu.Portal>
            <DropdownMenu.Content
              align="start"
              sideOffset={6}
              className="z-50 w-56 rounded-lg border border-[#E1DFDD] bg-white p-1.5 text-[#242424] shadow-xl"
            >
              <DropdownMenu.Item
                onSelect={() => {
                  onClose();
                  onNewFolder();
                }}
                className="flex cursor-pointer items-center gap-2.5 rounded-md px-3 py-2 text-xs font-medium outline-none hover:bg-[#F5F5F5]"
              >
                <FolderPlus className="h-4 w-4 text-[#5B5FC7]" />
                New folder
              </DropdownMenu.Item>
              <DropdownMenu.Item
                onSelect={() => {
                  onClose();
                  onUploadFile();
                }}
                className="flex cursor-pointer items-center gap-2.5 rounded-md px-3 py-2 text-xs font-medium outline-none hover:bg-[#F5F5F5]"
              >
                <FileUp className="h-4 w-4 text-[#0078D4]" />
                Files upload
              </DropdownMenu.Item>
            </DropdownMenu.Content>
          </DropdownMenu.Portal>
        </DropdownMenu.Root>
      </div>

      <nav className="flex-1 space-y-5 overflow-y-auto">
        <div className="space-y-0.5">
          <NavLink
            to="/dashboard"
            onClick={onClose}
            className={({ isActive }) => navLinkClass(isActive)}
          >
            <Home className="h-4 w-4 shrink-0 text-[#616161]" />
            <span>Home</span>
          </NavLink>

          <NavLink
            to="/files"
            onClick={onClose}
            className={({ isActive }) => navLinkClass(isActive && !isRecycleBin)}
          >
            <FolderOpen className="h-4 w-4 shrink-0 text-[#616161]" />
            <span>My files</span>
          </NavLink>

          <NavLink
            to="/sync"
            onClick={onClose}
            className={({ isActive }) => navLinkClass(isActive)}
          >
            <RefreshCw className="h-4 w-4 shrink-0 text-[#616161]" />
            <span>Sync Center</span>
          </NavLink>

          <NavLink
            to="/storage"
            onClick={onClose}
            className={({ isActive }) => navLinkClass(isActive)}
          >
            <HardDrive className="h-4 w-4 shrink-0 text-[#616161]" />
            <span>Storage</span>
          </NavLink>

          <NavLink
            to="/files?deleted=1"
            onClick={onClose}
            className={() => navLinkClass(isRecycleBin)}
          >
            <Trash2 className="h-4 w-4 shrink-0 text-[#616161]" />
            <span>Recycle bin</span>
          </NavLink>
        </div>

        {isAdmin && (
          <div className="space-y-1 pt-1">
            <div className="px-3 pb-1 text-[11px] font-semibold text-[#616161]">
              Administration
            </div>
            <NavLink
              to="/permissions"
              onClick={onClose}
              className={({ isActive }) => navLinkClass(isActive)}
            >
              <Lock className="h-4 w-4 shrink-0 text-[#616161]" />
              <span>Permissions</span>
            </NavLink>
            <NavLink
              to="/users"
              onClick={onClose}
              className={({ isActive }) => navLinkClass(isActive)}
            >
              <Users className="h-4 w-4 shrink-0 text-[#616161]" />
              <span>Users & Depts</span>
            </NavLink>
            <NavLink
              to="/audit-logs"
              onClick={onClose}
              className={({ isActive }) => navLinkClass(isActive)}
            >
              <ShieldCheck className="h-4 w-4 shrink-0 text-[#616161]" />
              <span>Audit Logs</span>
            </NavLink>
          </div>
        )}

        {/* Quick access / Cluster status matching bottom-left OneDrive section */}
        <div className="border-t border-[#E1DFDD] px-3 pt-3">
          <div className="text-xs font-semibold text-[#242424]">Quick access</div>
          <p className="mt-1 text-[11px] leading-relaxed text-[#616161]">
            {formatBytes(usedBytes)} active across 3 distributed storage nodes:
          </p>
          <div className="mt-2 space-y-1.5">
            {servers.map((srv) => (
              <div key={srv.id} className="flex items-center justify-between text-[11px]">
                <span className="flex items-center gap-1.5 capitalize text-[#424242]">
                  <Cloud className="h-3 w-3 text-[#0078D4]" />
                  {srv.role} ({srv.region})
                </span>
                <span
                  className={`h-2 w-2 rounded-full ${
                    srv.status === 'healthy'
                      ? 'bg-emerald-500'
                      : srv.status === 'degraded'
                      ? 'bg-amber-500'
                      : 'bg-rose-500'
                  }`}
                />
              </div>
            ))}
          </div>
        </div>
      </nav>
    </div>
  );

  return (
    <>
      <aside className="hidden shrink-0 lg:block">{content}</aside>
      {mobileOpen && (
        <div className="fixed inset-0 z-40 flex lg:hidden">
          <div className="fixed inset-0 bg-black/30" onClick={onClose} />
          <div className="relative z-50 flex">{content}</div>
        </div>
      )}
    </>
  );
}
