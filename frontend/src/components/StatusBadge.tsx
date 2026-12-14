import { cn } from '../lib/utils';

type Tone = 'green' | 'amber' | 'red' | 'blue' | 'slate';

const TONE_MAP: Record<Tone, string> = {
  green: 'bg-emerald-50 text-emerald-700 ring-emerald-600/20',
  amber: 'bg-amber-50 text-amber-700 ring-amber-600/20',
  red: 'bg-rose-50 text-rose-700 ring-rose-600/20',
  blue: 'bg-[#F2F3FC] text-[#4F52B2] ring-[#5B5FC7]/25',
  slate: 'bg-[#F5F5F5] text-[#616161] ring-[#D1D1D1]',
};

const STATUS_TONE: Record<string, Tone> = {
  healthy: 'green',
  replicated: 'green',
  archived: 'green',
  completed: 'green',
  ok: 'green',
  uploaded: 'blue',
  repaired: 'blue',
  running: 'blue',
  replicating: 'blue',
  pending: 'amber',
  degraded: 'amber',
  partial_failure: 'amber',
  offline: 'red',
  failed: 'red',
  denied: 'red',
  unknown: 'slate',
  skipped: 'slate',
  cancelled: 'slate',
};

export function StatusBadge({ status, label }: { status: string; label?: string }) {
  const tone = STATUS_TONE[status] ?? 'slate';
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1.5 rounded-full px-2.5 py-0.5 text-xs font-medium ring-1 ring-inset capitalize',
        TONE_MAP[tone]
      )}
    >
      <span
        className={cn(
          'h-1.5 w-1.5 rounded-full',
          tone === 'green' && 'bg-emerald-600',
          tone === 'amber' && 'bg-amber-500',
          tone === 'red' && 'bg-rose-600',
          tone === 'blue' && 'bg-[#5B5FC7]',
          tone === 'slate' && 'bg-[#707070]'
        )}
      />
      {label ?? status.replace(/_/g, ' ')}
    </span>
  );
}
