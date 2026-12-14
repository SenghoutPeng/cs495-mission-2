import { useCallback, useEffect, useState } from 'react';
import { useOutletContext } from 'react-router-dom';
import { ChevronDown, ChevronRight, RefreshCw, RotateCw } from 'lucide-react';
import { toast } from 'sonner';
import type { LayoutOutletContext } from '../components/Layout';
import { CardGridSkeleton, TableSkeleton } from '../components/Skeletons';
import { StatusBadge } from '../components/StatusBadge';
import { useAuth } from '../context/AuthContext';
import { api } from '../lib/api';
import { formatDateTime } from '../lib/format';
import type { SyncItem, SyncRun, SyncStatusResponse } from '../types/api';

export function SyncCenterPage() {
  const { isAdmin } = useAuth();
  const { syncEpoch } = useOutletContext<LayoutOutletContext>();
  const [status, setStatus] = useState<SyncStatusResponse | null>(null);
  const [runs, setRuns] = useState<SyncRun[]>([]);
  const [expandedRunId, setExpandedRunId] = useState<string | null>(null);
  const [runItems, setRunItems] = useState<Record<string, SyncItem[]>>({});
  const [loading, setLoading] = useState(true);
  const [syncing, setSyncing] = useState(false);

  const load = useCallback(async () => {
    try {
      const [st, rs] = await Promise.all([api.syncStatus(), api.listSyncRuns()]);
      setStatus(st);
      setRuns(rs.runs ?? []);
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Failed loading sync state');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load, syncEpoch]);

  const handleTriggerSync = async () => {
    setSyncing(true);
    try {
      const res = await api.triggerSync();
      toast.success(res.run.summary);
      setExpandedRunId(res.run.id);
      setRunItems((prev) => ({ ...prev, [res.run.id]: res.items }));
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Sync failed');
    } finally {
      setSyncing(false);
    }
  };

  const handleRetryFailed = async () => {
    try {
      const res = await api.retryFailedTasks();
      toast.success(`Re-queued ${res.requeued} failed task(s)`);
      await load();
    } catch (err) {
      toast.error(err instanceof Error ? err.message : 'Retry failed');
    }
  };

  const toggleRunDetails = async (runId: string) => {
    if (expandedRunId === runId) {
      setExpandedRunId(null);
      return;
    }
    setExpandedRunId(runId);
    if (!runItems[runId]) {
      try {
        const res = await api.getSyncRun(runId);
        setRunItems((prev) => ({ ...prev, [runId]: res.items ?? [] }));
      } catch (err) {
        toast.error(err instanceof Error ? err.message : 'Failed loading sync details');
      }
    }
  };

  if (loading) {
    return (
      <div className="space-y-6">
        <CardGridSkeleton count={4} />
        <TableSkeleton rows={5} />
      </div>
    );
  }

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-semibold tracking-tight text-[#242424]">Sync Center</h1>
          <p className="mt-0.5 text-xs text-[#616161]">
            Reconcile Primary and Secondary storage, enforce tombstones, repair drifted replicas, and monitor durable tasks.
          </p>
        </div>

        {isAdmin && (
          <div className="flex items-center gap-2">
            {(status?.failed_tasks ?? 0) > 0 && (
              <button
                type="button"
                onClick={() => void handleRetryFailed()}
                className="inline-flex items-center gap-1.5 rounded-md border border-[#D1D1D1] bg-white px-3.5 py-2 text-xs font-medium text-[#242424] hover:bg-[#F5F5F5]"
              >
                <RotateCw className="h-3.5 w-3.5" /> Retry failed
              </button>
            )}
            <button
              type="button"
              disabled={syncing}
              onClick={() => void handleTriggerSync()}
              className="inline-flex items-center gap-1.5 rounded-md bg-[#5B5FC7] px-4 py-2 text-xs font-medium text-white shadow-xs transition hover:bg-[#4F52B2] disabled:opacity-60"
            >
              <RefreshCw className={`h-3.5 w-3.5 ${syncing ? 'animate-spin' : ''}`} />
              {syncing ? 'Reconciling...' : 'Run full sync'}
            </button>
          </div>
        )}
      </div>

      {/* Queue Counters */}
      <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
        <div className="rounded-xl border border-[#E1DFDD] bg-[#FAFAFA] p-4">
          <div className="text-xs text-[#616161]">Pending tasks</div>
          <div className="mt-1.5 text-2xl font-semibold text-amber-600">{status?.pending_tasks ?? 0}</div>
        </div>
        <div className="rounded-xl border border-[#E1DFDD] bg-[#FAFAFA] p-4">
          <div className="text-xs text-[#616161]">In progress</div>
          <div className="mt-1.5 text-2xl font-semibold text-[#5B5FC7]">{status?.in_progress_tasks ?? 0}</div>
        </div>
        <div className="rounded-xl border border-[#E1DFDD] bg-[#FAFAFA] p-4">
          <div className="text-xs text-[#616161]">Failed (retrying)</div>
          <div className="mt-1.5 text-2xl font-semibold text-rose-600">{status?.failed_tasks ?? 0}</div>
        </div>
        <div className="rounded-xl border border-[#E1DFDD] bg-[#FAFAFA] p-4">
          <div className="text-xs text-[#616161]">Completed</div>
          <div className="mt-1.5 text-2xl font-semibold text-emerald-600">{status?.completed_tasks ?? 0}</div>
        </div>
      </div>

      {/* Sync Runs History */}
      <div className="overflow-hidden rounded-xl border border-[#E1DFDD] bg-white">
        <div className="border-b border-[#EDEBE9] bg-[#FAFAFA] px-5 py-3">
          <h2 className="text-xs font-semibold uppercase tracking-wider text-[#616161]">Synchronization runs</h2>
        </div>
        {runs.length === 0 ? (
          <p className="px-5 py-8 text-center text-xs text-[#616161]">No synchronization runs executed yet.</p>
        ) : (
          <div className="divide-y divide-[#EDEBE9]">
            {runs.map((run) => {
              const expanded = expandedRunId === run.id;
              const items = runItems[run.id] ?? [];
              return (
                <div key={run.id}>
                  <button
                    type="button"
                    onClick={() => void toggleRunDetails(run.id)}
                    className="flex w-full items-center justify-between gap-4 px-5 py-3.5 text-left transition hover:bg-[#F5F5F5]"
                  >
                    <div className="flex min-w-0 items-center gap-3">
                      {expanded ? (
                        <ChevronDown className="h-4 w-4 shrink-0 text-[#616161]" />
                      ) : (
                        <ChevronRight className="h-4 w-4 shrink-0 text-[#616161]" />
                      )}
                      <div className="min-w-0">
                        <div className="truncate text-sm font-medium text-[#242424]">{run.summary}</div>
                        <div className="text-xs text-[#616161]">
                          Triggered by {run.triggered_by_username || 'system'} · {formatDateTime(run.started_at)}
                        </div>
                      </div>
                    </div>
                    <div className="flex shrink-0 items-center gap-3">
                      <span className="text-xs text-[#616161]">
                        {run.repaired_items} repaired / {run.checked_items} checked
                      </span>
                      <StatusBadge status={run.status} />
                    </div>
                  </button>
                  {expanded && (
                    <div className="border-t border-[#EDEBE9] bg-[#FAFAFA] px-6 py-4">
                      {items.length === 0 ? (
                        <p className="text-xs text-[#616161]">No item records in this run.</p>
                      ) : (
                        <div className="overflow-x-auto rounded-lg border border-[#E1DFDD] bg-white">
                          <table className="min-w-full divide-y divide-[#EDEBE9] text-xs">
                            <thead className="bg-[#FAFAFA] text-left font-medium text-[#616161]">
                              <tr>
                                <th className="px-3 py-2">Entity</th>
                                <th className="px-3 py-2">Action</th>
                                <th className="px-3 py-2">Path</th>
                                <th className="px-3 py-2">Status</th>
                                <th className="px-3 py-2">Details</th>
                              </tr>
                            </thead>
                            <tbody className="divide-y divide-[#EDEBE9]">
                              {items.map((it) => (
                                <tr key={it.id} className="hover:bg-[#F5F5F5]">
                                  <td className="px-3 py-2 font-medium text-[#242424]">
                                    <span className="mr-1.5 text-[10px] uppercase text-[#707070]">{it.entity_type}</span>
                                    {it.entity_name}
                                  </td>
                                  <td className="px-3 py-2 font-mono text-[#4F52B2]">{it.action}</td>
                                  <td className="px-3 py-2 text-[#616161]">
                                    {it.source_node} → {it.target_node}
                                  </td>
                                  <td className="px-3 py-2">
                                    <StatusBadge status={it.status} />
                                  </td>
                                  <td className="px-3 py-2 text-[#424242]">{it.details}</td>
                                </tr>
                              ))}
                            </tbody>
                          </table>
                        </div>
                      )}
                    </div>
                  )}
                </div>
              );
            })}
          </div>
        )}
      </div>

      {/* Recent Durable Replication Tasks */}
      <div className="overflow-hidden rounded-xl border border-[#E1DFDD] bg-white">
        <div className="border-b border-[#EDEBE9] bg-[#FAFAFA] px-5 py-3">
          <h2 className="text-xs font-semibold uppercase tracking-wider text-[#616161]">Recent replication queue tasks</h2>
        </div>
        <div className="overflow-x-auto">
          <table className="min-w-full divide-y divide-[#EDEBE9] text-xs">
            <thead className="bg-[#FAFAFA] text-left font-medium text-[#616161]">
              <tr>
                <th className="px-4 py-2.5">Task</th>
                <th className="px-4 py-2.5">Target node</th>
                <th className="px-4 py-2.5">Status</th>
                <th className="px-4 py-2.5">Attempts</th>
                <th className="px-4 py-2.5">Error / Timestamp</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-[#EDEBE9]">
              {(status?.recent_tasks ?? []).map((t) => (
                <tr key={t.id} className="hover:bg-[#F5F5F5]">
                  <td className="px-4 py-2.5 font-mono font-medium text-[#242424]">{t.task_type}</td>
                  <td className="px-4 py-2.5 capitalize text-[#424242]">{t.target_server_role}</td>
                  <td className="px-4 py-2.5">
                    <StatusBadge status={t.status} />
                  </td>
                  <td className="px-4 py-2.5 text-[#424242]">
                    {t.attempts}/{t.max_attempts}
                  </td>
                  <td className="px-4 py-2.5 text-[#616161]">
                    {t.last_error ? (
                      <span className="text-rose-600">{t.last_error}</span>
                    ) : (
                      formatDateTime(t.completed_at ?? t.created_at)
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </div>
    </div>
  );
}
