export function TableSkeleton({ rows = 6 }: { rows?: number }) {
  return (
    <div className="divide-y divide-[#EDEBE9] rounded-xl border border-[#E1DFDD] bg-white">
      {Array.from({ length: rows }).map((_, i) => (
        <div key={i} className="flex items-center justify-between px-4 py-3.5 animate-pulse">
          <div className="flex items-center gap-3">
            <div className="h-6 w-6 rounded bg-[#EDEBE9]" />
            <div className="space-y-1.5">
              <div className="h-3.5 w-48 rounded bg-[#EDEBE9]" />
              <div className="h-2.5 w-28 rounded bg-[#F5F5F5]" />
            </div>
          </div>
          <div className="h-5 w-24 rounded-full bg-[#EDEBE9]" />
        </div>
      ))}
    </div>
  );
}

export function CardGridSkeleton({ count = 4 }: { count?: number }) {
  return (
    <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 lg:grid-cols-4">
      {Array.from({ length: count }).map((_, i) => (
        <div key={i} className="rounded-xl border border-[#E1DFDD] bg-white p-5 animate-pulse">
          <div className="h-3 w-24 rounded bg-[#EDEBE9]" />
          <div className="mt-3 h-7 w-16 rounded bg-[#EDEBE9]" />
          <div className="mt-2 h-2.5 w-32 rounded bg-[#F5F5F5]" />
        </div>
      ))}
    </div>
  );
}
