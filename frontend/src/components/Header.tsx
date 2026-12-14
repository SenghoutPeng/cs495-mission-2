import React, { useEffect, useState } from 'react';
import { Link, useLocation, useNavigate } from 'react-router-dom';
import * as DropdownMenu from '@radix-ui/react-dropdown-menu';
import {
  FolderPlus,
  FileUp,
  HelpCircle,
  LayoutGrid,
  LogOut,
  Menu,
  Plus,
  RefreshCw,
  Search,
  Settings,
  X,
} from 'lucide-react';
import { toast } from 'sonner';
import { useAuth } from '../context/AuthContext';
import { api } from '../lib/api';

interface HeaderProps {
  onMenuClick: () => void;
  onSyncComplete?: () => void;
  onNewFolder: () => void;
  onUploadFile: () => void;
}

export function OneDriveLogo() {
  return (
    <svg viewBox="0 0 40 28" className="h-6 w-8 shrink-0" aria-hidden="true">
      <path
        d="M15.6 8.6a8.6 8.6 0 0 1 16.3 2.5A6.5 6.5 0 0 1 31.5 24H9.2a6.2 6.2 0 0 1-.8-12.3 8.6 8.6 0 0 1 7.2-3.1Z"
        fill="#0078D4"
      />
      <path
        d="M23.5 11.1A6.5 6.5 0 0 1 31.5 24H16.2l7.3-12.9Z"
        fill="#28A8EA"
        opacity="0.9"
      />
    </svg>
  );
}

export function Header({ onMenuClick, onSyncComplete, onNewFolder, onUploadFile }: HeaderProps) {
  const { user, isAdmin, logout } = useAuth();
  const navigate = useNavigate();
  const location = useLocation();
  const [syncing, setSyncing] = useState(false);

  const urlQuery = new URLSearchParams(location.search).get('q') ?? '';
  const [searchText, setSearchText] = useState(urlQuery);

  useEffect(() => {
    setSearchText(urlQuery);
  }, [urlQuery]);

  const handleSearchSubmit = (e: React.FormEvent) => {
    e.preventDefault();
    const trimmed = searchText.trim();
    navigate(trimmed ? `/files?q=${encodeURIComponent(trimmed)}` : '/files');
  };

  const handleGlobalSync = async () => {
    if (!isAdmin) return;
    setSyncing(true);
    try {
      const res = await api.triggerSync();
      toast.success(res.run.summary || 'Cluster synchronization completed');
      onSyncComplete?.();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Synchronization failed');
    } finally {
      setSyncing(false);
    }
  };

  const initial = (user?.full_name || user?.username || 'U').charAt(0).toUpperCase();

  return (
    <header className="flex h-12 shrink-0 items-center justify-between gap-3 border-b border-[#E1DFDD] bg-[#EBEBEB] px-3 sm:px-4">
      {/* Left: Microsoft App Launcher Waffle + OneDrive/VaultSync Brand */}
      <div className="flex items-center gap-2.5">
        <button
          type="button"
          onClick={onMenuClick}
          className="rounded p-1.5 text-[#424242] hover:bg-[#E0E0E0] lg:hidden"
          aria-label="Open navigation"
        >
          <Menu className="h-5 w-5" />
        </button>
        <Link
          to="/dashboard"
          className="hidden h-8 w-8 items-center justify-center rounded text-[#424242] hover:bg-[#E0E0E0] md:inline-flex"
          title="VaultSync Home"
        >
          <LayoutGrid className="h-4 w-4" />
        </Link>
        <Link to="/dashboard" className="flex items-center gap-2">
          <OneDriveLogo />
          <span className="text-sm font-semibold tracking-tight text-[#242424]">
            VaultSync
          </span>
        </Link>
      </div>

      {/* Center: Clean Fluent White Search Box */}
      <form
        onSubmit={handleSearchSubmit}
        className="hidden h-8 max-w-xl flex-1 items-center rounded-md border border-[#E1DFDD] bg-white px-3 shadow-[0_1px_2px_rgba(0,0,0,0.04)] focus-within:border-[#5B5FC7] md:flex"
      >
        <Search className="mr-2.5 h-4 w-4 shrink-0 text-[#616161]" />
        <input
          type="text"
          value={searchText}
          onChange={(e) => {
            const val = e.target.value;
            setSearchText(val);
            if (location.pathname === '/files') {
              navigate(val.trim() ? `/files?q=${encodeURIComponent(val)}` : '/files', {
                replace: true,
              });
            }
          }}
          placeholder="Search"
          className="w-full bg-transparent text-xs text-[#242424] placeholder-[#707070] focus:outline-none"
        />
        {searchText && (
          <button
            type="button"
            onClick={() => {
              setSearchText('');
              if (location.pathname === '/files') navigate('/files', { replace: true });
            }}
            className="ml-1.5 rounded p-0.5 text-[#707070] hover:bg-[#F5F5F5] hover:text-[#242424]"
            aria-label="Clear search"
          >
            <X className="h-3.5 w-3.5" />
          </button>
        )}
      </form>

      {/* Right: Create/Upload, Sync Button, Utility Icons & User Avatar */}
      <div className="flex items-center gap-1.5 sm:gap-2">
        <DropdownMenu.Root>
          <DropdownMenu.Trigger asChild>
            <button
              type="button"
              className="inline-flex items-center gap-1.5 rounded-md bg-[#5B5FC7] px-3 py-1.5 text-xs font-medium text-white shadow-xs transition hover:bg-[#4F52B2]"
            >
              <Plus className="h-3.5 w-3.5" />
              <span className="hidden sm:inline">Create or upload</span>
            </button>
          </DropdownMenu.Trigger>
          <DropdownMenu.Portal>
            <DropdownMenu.Content
              align="end"
              sideOffset={6}
              className="z-50 w-48 rounded-lg border border-[#E1DFDD] bg-white p-1.5 text-[#242424] shadow-xl"
            >
              <DropdownMenu.Item
                onSelect={onNewFolder}
                className="flex cursor-pointer items-center gap-2.5 rounded-md px-3 py-2 text-xs font-medium outline-none hover:bg-[#F5F5F5]"
              >
                <FolderPlus className="h-4 w-4 text-[#5B5FC7]" />
                New folder
              </DropdownMenu.Item>
              <DropdownMenu.Item
                onSelect={onUploadFile}
                className="flex cursor-pointer items-center gap-2.5 rounded-md px-3 py-2 text-xs font-medium outline-none hover:bg-[#F5F5F5]"
              >
                <FileUp className="h-4 w-4 text-[#0078D4]" />
                Files upload
              </DropdownMenu.Item>
            </DropdownMenu.Content>
          </DropdownMenu.Portal>
        </DropdownMenu.Root>

        {isAdmin && (
          <button
            type="button"
            disabled={syncing}
            onClick={() => void handleGlobalSync()}
            className="inline-flex items-center gap-1.5 rounded-md border border-[#D1D1D1] bg-white px-3 py-1.5 text-xs font-medium text-[#242424] shadow-xs transition hover:bg-[#F5F5F5] disabled:opacity-60"
            title="Synchronize Primary, Secondary, and Archive nodes"
          >
            <RefreshCw className={`h-3.5 w-3.5 text-[#5B5FC7] ${syncing ? 'animate-spin' : ''}`} />
            <span>{syncing ? 'Syncing...' : 'Sync'}</span>
          </button>
        )}

        <a
          href="/api/docs"
          target="_blank"
          rel="noreferrer"
          title="Swagger / OpenAPI Documentation"
          className="hidden rounded p-1.5 text-[#424242] hover:bg-[#E0E0E0] sm:inline-flex"
        >
          <HelpCircle className="h-4 w-4" />
        </a>

        <Link
          to="/settings"
          title="Settings"
          className="hidden rounded p-1.5 text-[#424242] hover:bg-[#E0E0E0] sm:inline-flex"
        >
          <Settings className="h-4 w-4" />
        </Link>

        <DropdownMenu.Root>
          <DropdownMenu.Trigger asChild>
            <button
              type="button"
              className="relative ml-1 flex h-8 w-8 items-center justify-center rounded-full bg-[#5B5FC7] text-xs font-semibold text-white ring-1 ring-black/10 transition hover:bg-[#4F52B2]"
              title={user?.full_name || user?.email}
            >
              {initial}
              <span className="absolute -bottom-0.5 -right-0.5 h-2.5 w-2.5 rounded-full bg-emerald-500 ring-2 ring-[#EBEBEB]" />
            </button>
          </DropdownMenu.Trigger>
          <DropdownMenu.Portal>
            <DropdownMenu.Content
              align="end"
              sideOffset={8}
              className="z-50 w-64 rounded-xl border border-[#E1DFDD] bg-white p-3 text-[#242424] shadow-xl"
            >
              <div className="border-b border-[#EDEBE9] pb-3">
                <div className="text-sm font-semibold text-[#242424]">{user?.full_name}</div>
                <div className="text-xs text-[#616161]">{user?.email}</div>
                <div className="mt-1.5 inline-block rounded bg-[#F2F3FC] px-2 py-0.5 text-[10px] font-semibold uppercase tracking-wide text-[#4F52B2]">
                  {user?.roles?.join(', ') || 'user'}
                </div>
              </div>
              <div className="mt-2 space-y-1">
                <DropdownMenu.Item asChild>
                  <Link
                    to="/settings"
                    className="flex cursor-pointer items-center gap-2.5 rounded-md px-2.5 py-2 text-xs font-medium text-[#242424] outline-none hover:bg-[#F5F5F5]"
                  >
                    <Settings className="h-4 w-4 text-[#616161]" /> Account & Settings
                  </Link>
                </DropdownMenu.Item>
                <DropdownMenu.Item
                  onSelect={() => void logout()}
                  className="flex cursor-pointer items-center gap-2.5 rounded-md px-2.5 py-2 text-xs font-medium text-rose-600 outline-none hover:bg-rose-50"
                >
                  <LogOut className="h-4 w-4" /> Sign out
                </DropdownMenu.Item>
              </div>
            </DropdownMenu.Content>
          </DropdownMenu.Portal>
        </DropdownMenu.Root>
      </div>
    </header>
  );
}
