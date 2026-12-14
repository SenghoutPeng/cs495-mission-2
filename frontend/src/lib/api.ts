import type {
  AuditLog,
  DashboardSummary,
  Department,
  FileRecord,
  FileVersion,
  Folder,
  FolderDetails,
  FolderPermission,
  StorageServer,
  SyncItem,
  SyncRun,
  SyncStatusResponse,
  User,
} from '../types/api';

const BASE_URL = (import.meta.env.VITE_API_BASE_URL as string | undefined)?.replace(/\/+$/, '') ?? '';

export class ApiError extends Error {
  status: number;
  code: string;

  constructor(message: string, status: number, code = 'api_error') {
    super(message);
    this.status = status;
    this.code = code;
  }
}

export function getCookieValue(name: string): string | null {
  if (typeof document === 'undefined') return null;
  const escaped = name.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
  const match = document.cookie.match(new RegExp(`(?:^|; )${escaped}=([^;]*)`));
  return match ? decodeURIComponent(match[1]) : null;
}

async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
  const method = (init.method ?? 'GET').toUpperCase();
  const headers = new Headers(init.headers ?? {});

  if (!(init.body instanceof FormData) && !headers.has('Content-Type') && init.body !== undefined) {
    headers.set('Content-Type', 'application/json');
  }

  if (['POST', 'PUT', 'PATCH', 'DELETE'].includes(method)) {
    const csrf = getCookieValue('vaultsync_csrf');
    if (csrf) {
      headers.set('X-CSRF-Token', csrf);
    }
  }

  const resp = await fetch(`${BASE_URL}${path}`, {
    ...init,
    credentials: 'include',
    headers,
  });

  if (!resp.ok) {
    let code = 'api_error';
    let message = `Request failed (${resp.status})`;
    try {
      const data = await resp.json();
      if (data?.error?.message) message = data.error.message;
      if (data?.error?.code) code = data.error.code;
    } catch {
      // ignore non-JSON error body
    }
    throw new ApiError(message, resp.status, code);
  }

  if (resp.status === 204) {
    return undefined as T;
  }
  return resp.json() as Promise<T>;
}

export function uploadFileWithProgress(
  folderId: string,
  file: File,
  onProgress?: (percent: number) => void
): Promise<{ file: FileRecord }> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest();
    xhr.open('POST', `${BASE_URL}/api/files/upload?folder_id=${encodeURIComponent(folderId)}`);
    xhr.withCredentials = true;

    const csrf = getCookieValue('vaultsync_csrf');
    if (csrf) {
      xhr.setRequestHeader('X-CSRF-Token', csrf);
    }

    xhr.upload.onprogress = (evt) => {
      if (evt.lengthComputable && onProgress) {
        onProgress(Math.round((evt.loaded / evt.total) * 100));
      }
    };

    xhr.onload = () => {
      try {
        const body = JSON.parse(xhr.responseText || '{}');
        if (xhr.status >= 200 && xhr.status < 300) {
          resolve(body);
        } else {
          reject(new ApiError(body?.error?.message ?? 'Upload failed', xhr.status, body?.error?.code ?? 'upload_error'));
        }
      } catch {
        reject(new ApiError(`Upload failed (${xhr.status})`, xhr.status));
      }
    };

    xhr.onerror = () => reject(new ApiError('Network error during upload', 0, 'network_error'));

    const form = new FormData();
    form.append('folder_id', folderId);
    form.append('file', file);
    xhr.send(form);
  });
}

export const api = {
  // Auth
  login: (identifier: string, password: string) =>
    request<{ user: User; csrf_token: string }>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify({ identifier, password }),
    }),
  logout: () => request<{ logged_out: boolean }>('/api/auth/logout', { method: 'POST' }),
  me: () => request<{ user: User }>('/api/auth/me'),
  changePassword: (current_password: string, new_password: string) =>
    request<{ updated: boolean }>('/api/auth/password', {
      method: 'POST',
      body: JSON.stringify({ current_password, new_password }),
    }),

  // Dashboard
  dashboard: () => request<DashboardSummary>('/api/dashboard'),

  // Folders
  listFolders: (params?: { parent_id?: string; all?: boolean; search?: string }) => {
    const sp = new URLSearchParams();
    if (params?.parent_id) sp.set('parent_id', params.parent_id);
    if (params?.all) sp.set('all', 'true');
    if (params?.search) sp.set('search', params.search);
    const qs = sp.toString();
    return request<{ folders: Folder[] }>(`/api/folders${qs ? `?${qs}` : ''}`);
  },
  createFolder: (input: { name: string; parent_id?: string | null; department_id?: string | null }) =>
    request<{ folder: Folder }>('/api/folders', {
      method: 'POST',
      body: JSON.stringify(input),
    }),
  getFolder: (id: string) => request<FolderDetails>(`/api/folders/${id}`),
  updateFolder: (id: string, input: { name?: string; parent_id?: string | null; move_to_root?: boolean }) =>
    request<{ folder: Folder }>(`/api/folders/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(input),
    }),
  deleteFolder: (id: string) => request<{ deleted: boolean }>(`/api/folders/${id}`, { method: 'DELETE' }),
  getFolderPermissions: (id: string) =>
    request<{ permissions: FolderPermission[] }>(`/api/folders/${id}/permissions`),
  setFolderPermissions: (
    id: string,
    permissions: Array<{
      user_id?: string | null;
      department_id?: string | null;
      can_read: boolean;
      can_write: boolean;
      can_delete: boolean;
      can_manage: boolean;
    }>
  ) =>
    request<{ permissions: FolderPermission[] }>(`/api/folders/${id}/permissions`, {
      method: 'PUT',
      body: JSON.stringify({ permissions }),
    }),

  // Files & Versions
  listFiles: (params?: { folder_id?: string; search?: string; include_deleted?: boolean }) => {
    const sp = new URLSearchParams();
    if (params?.folder_id) sp.set('folder_id', params.folder_id);
    if (params?.search) sp.set('search', params.search);
    if (params?.include_deleted) sp.set('include_deleted', 'true');
    const qs = sp.toString();
    return request<{ files: FileRecord[] }>(`/api/files${qs ? `?${qs}` : ''}`);
  },
  getFile: (id: string) => request<{ file: FileRecord }>(`/api/files/${id}`),
  updateFile: (id: string, input: { name?: string; folder_id?: string }) =>
    request<{ file: FileRecord }>(`/api/files/${id}`, {
      method: 'PATCH',
      body: JSON.stringify(input),
    }),
  deleteFile: (id: string) =>
    request<{ deleted: boolean; archive_preserved: boolean }>(`/api/files/${id}`, { method: 'DELETE' }),
  downloadFileUrl: (id: string) => `${BASE_URL}/api/files/${id}/download`,
  listVersions: (fileId: string) =>
    request<{ file: FileRecord; versions: FileVersion[] }>(`/api/files/${fileId}/versions`),
  downloadVersionUrl: (fileId: string, versionId: string) =>
    `${BASE_URL}/api/files/${fileId}/versions/${versionId}/download`,
  restoreVersion: (fileId: string, versionId: string) =>
    request<{ file: FileRecord }>(`/api/files/${fileId}/versions/${versionId}/restore`, { method: 'POST' }),

  // Sync & Storage
  triggerSync: () => request<{ run: SyncRun; items: SyncItem[] }>('/api/sync', { method: 'POST' }),
  syncStatus: () => request<SyncStatusResponse>('/api/sync/status'),
  listSyncRuns: () => request<{ runs: SyncRun[] }>('/api/sync/runs'),
  getSyncRun: (id: string) => request<{ run: SyncRun; items: SyncItem[] }>(`/api/sync/runs/${id}`),
  retryFailedTasks: () => request<{ requeued: number }>('/api/sync/tasks/retry', { method: 'POST' }),
  listStorageServers: () => request<{ servers: StorageServer[]; api_public_key?: string }>('/api/storage/servers'),
  checkStorageHealth: () => request<{ servers: StorageServer[] }>('/api/storage/health'),
  onboardStorageServer: (input: {
    role: string;
    ip: string;
    ssh_user?: string;
    remote_dir?: string;
    bootstrap_password?: string;
    bootstrap_key?: string;
  }) =>
    request<{ server: StorageServer; servers: StorageServer[] }>('/api/storage/servers', {
      method: 'POST',
      body: JSON.stringify(input),
    }),

  // Users, Departments, Audit
  listUsers: () => request<{ users: User[] }>('/api/users'),
  createUser: (input: {
    email: string;
    username: string;
    full_name: string;
    password: string;
    role: string;
    department_id?: string | null;
  }) => request<{ user: User }>('/api/users', { method: 'POST', body: JSON.stringify(input) }),
  updateUser: (
    id: string,
    input: { full_name?: string; role?: string; department_id?: string | null; is_active?: boolean; password?: string }
  ) => request<{ user: User }>(`/api/users/${id}`, { method: 'PATCH', body: JSON.stringify(input) }),
  deleteUser: (id: string) => request<{ deleted: boolean }>(`/api/users/${id}`, { method: 'DELETE' }),
  listDepartments: () => request<{ departments: Department[] }>('/api/departments'),
  createDepartment: (input: { name: string; description: string }) =>
    request<{ department: Department }>('/api/departments', { method: 'POST', body: JSON.stringify(input) }),
  listAuditLogs: (q = '') =>
    request<{ logs: AuditLog[] }>(`/api/audit-logs${q ? `?q=${encodeURIComponent(q)}` : ''}`),
};

