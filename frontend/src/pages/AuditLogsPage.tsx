import { useCallback, useEffect, useState } from 'react';
import { Search, ShieldCheck } from 'lucide-react';
import { toast } from 'sonner';
import { TableSkeleton } from '../components/Skeletons';
import { StatusBadge } from '../components/StatusBadge';
import { api } from '../lib/api';
import { formatDateTime } from '../lib/format';
import type { AuditLog } from '../types/api';

export function AuditLogsPage() {
  const [logs, setLogs] = useState<AuditLog[]>([]);
  const [query, setQuery] = useState('');
  const [loading, setLoading] = useState(true);

  const load = useCallback(async () => {
    try {
      const res = await api.listAuditLogs(query);
      setLogs(res.logs ?? []);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed loading audit logs');
    } finally {
      setLoading(false);
    }
  }, [query]);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="flex items-center gap-2 text-xl font-semibold tracking-tight text-[#242424]">
            <ShieldCheck className="h-5 w-5 text-[#5B5FC7]" />
            Audit Logs
          </h1>
          <p className="mt-0.5 text-xs text-[#616161]">
            Immutable record of authentication, file mutations, version restores, permission updates, and sync runs.
          </p>
        </div>
        <div className="relative w-full max-w-xs">
          <Search className="pointer-events-none absolute left-3 top-2 h-4 w-4 text-[#707070]" />
          <input
            type="search"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Filter by user, action, resource..."
            className="w-full rounded-md border border-[#C8C6C4] bg-white py-1.5 pl-9 pr-3 text-xs text-[#242424] placeholder-[#707070] focus:border-[#5B5FC7] focus:outline-none"
          />
        </div>
      </div>

      {loading ? (
        <TableSkeleton rows={8} />
      ) : (
        <div className="overflow-x-auto rounded-xl border border-[#E1DFDD] bg-white">
          <table className="min-w-full text-xs">
            <thead>
              <tr className="border-b border-[#EDEBE9] bg-[#FAFAFA] text-left font-medium text-[#616161]">
                <th className="px-4 py-3">Timestamp</th>
                <th className="px-4 py-3">User</th>
                <th className="px-4 py-3">Action</th>
                <th className="px-4 py-3">Resource</th>
                <th className="px-4 py-3">IP</th>
                <th className="px-4 py-3">Status</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[#EDEBE9]">
              {logs.map((log) => (
                <tr key={log.id} className="transition hover:bg-[#F5F5F5]">
                  <td className="whitespace-nowrap px-4 py-2.5 text-[#616161]">
                    {formatDateTime(log.created_at)}
                  </td>
                  <td className="px-4 py-2.5 font-medium text-[#242424]">{log.username}</td>
                  <td className="px-4 py-2.5 font-mono text-[#4F52B2]">{log.action}</td>
                  <td className="px-4 py-2.5 text-[#424242]">
                    {log.resource_type}: {log.resource_name || log.resource_id || '—'}
                  </td>
                  <td className="px-4 py-2.5 font-mono text-[#707070]">{log.ip_address || '—'}</td>
                  <td className="px-4 py-2.5">
                    <StatusBadge status={log.status} />
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}
