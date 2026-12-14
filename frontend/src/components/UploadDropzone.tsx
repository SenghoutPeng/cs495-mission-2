import { useRef, useState } from 'react';
import { CheckCircle2, UploadCloud, X, AlertCircle } from 'lucide-react';
import { toast } from 'sonner';
import { uploadFileWithProgress } from '../lib/api';

interface UploadDropzoneProps {
  folderId: string;
  disabled?: boolean;
  onUploaded: () => void | Promise<void>;
}

interface UploadTask {
  id: string;
  name: string;
  progress: number;
  status: 'uploading' | 'done' | 'error';
  error?: string;
}

export function UploadDropzone({ folderId, disabled = false, onUploaded }: UploadDropzoneProps) {
  const inputRef = useRef<HTMLInputElement | null>(null);
  const [dragging, setDragging] = useState(false);
  const [tasks, setTasks] = useState<UploadTask[]>([]);

  const handleFiles = async (fileList: FileList | null) => {
    if (!fileList || fileList.length === 0 || disabled) return;
    const files = Array.from(fileList);

    for (const file of files) {
      const taskId = `${file.name}-${Date.now()}-${Math.random()}`;
      setTasks((prev) => [...prev, { id: taskId, name: file.name, progress: 0, status: 'uploading' }]);

      try {
        const res = await uploadFileWithProgress(folderId, file, (pct) => {
          setTasks((prev) => prev.map((t) => (t.id === taskId ? { ...t, progress: pct } : t)));
        });
        setTasks((prev) =>
          prev.map((t) => (t.id === taskId ? { ...t, progress: 100, status: 'done' } : t))
        );
        toast.success(`Uploaded "${res.file.name}" to Primary (${res.file.replication_status})`);
        await onUploaded();
      } catch (err) {
        const msg = err instanceof Error ? err.message : 'Upload failed';
        setTasks((prev) =>
          prev.map((t) => (t.id === taskId ? { ...t, status: 'error', error: msg } : t))
        );
        toast.error(`Failed uploading ${file.name}: ${msg}`);
      }
    }
  };

  return (
    <>
      <div
        onDragOver={(e) => {
          e.preventDefault();
          if (!disabled) setDragging(true);
        }}
        onDragLeave={() => setDragging(false)}
        onDrop={(e) => {
          e.preventDefault();
          setDragging(false);
          void handleFiles(e.dataTransfer.files);
        }}
        onClick={() => !disabled && inputRef.current?.click()}
        className={`flex cursor-pointer items-center justify-between gap-4 rounded-xl border border-dashed px-5 py-4 transition ${
          disabled
            ? 'cursor-not-allowed border-[#E1DFDD] bg-[#F5F5F5] opacity-60'
            : dragging
            ? 'border-[#5B5FC7] bg-[#F2F3FC]'
            : 'border-[#C8C6C4] bg-[#FAFAFA] hover:border-[#5B5FC7] hover:bg-[#F2F3FC]/50'
        }`}
      >
        <input
          ref={inputRef}
          type="file"
          multiple
          className="hidden"
          onChange={(e) => {
            void handleFiles(e.target.files);
            e.target.value = '';
          }}
        />
        <div className="flex items-center gap-3.5">
          <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg bg-[#E8E9FA] text-[#5B5FC7]">
            <UploadCloud className="h-5 w-5" />
          </div>
          <div>
            <p className="text-sm font-medium text-[#242424]">
              Drag & drop files here, or <span className="text-[#5B5FC7]">upload from device</span>
            </p>
            <p className="text-xs text-[#616161]">
              Streams to Primary with SHA-256 verification, then replicates to Secondary & immutable Archive.
            </p>
          </div>
        </div>
        <span className="hidden rounded-md border border-[#D1D1D1] bg-white px-3.5 py-1.5 text-xs font-medium text-[#242424] sm:inline-block">
          Browse files
        </span>
      </div>

      {/* Floating bottom-right upload status card */}
      {tasks.length > 0 && (
        <div className="fixed bottom-0 right-6 z-40 w-80 overflow-hidden rounded-t-xl border border-[#E1DFDD] bg-white shadow-2xl">
          <div className="flex items-center justify-between border-b border-[#EDEBE9] bg-[#F5F5F5] px-4 py-2.5">
            <span className="text-xs font-semibold text-[#242424]">
              {tasks.some((t) => t.status === 'uploading')
                ? `Uploading ${tasks.filter((t) => t.status === 'uploading').length} item(s)`
                : `${tasks.length} upload(s) finished`}
            </span>
            <button
              type="button"
              onClick={() => setTasks((prev) => prev.filter((t) => t.status === 'uploading'))}
              className="rounded p-1 text-[#616161] hover:bg-[#E1DFDD] hover:text-[#242424]"
              title="Close"
            >
              <X className="h-3.5 w-3.5" />
            </button>
          </div>
          <div className="max-h-56 divide-y divide-[#EDEBE9] overflow-y-auto px-4 py-2">
            {tasks.map((t) => (
              <div key={t.id} className="space-y-1.5 py-2">
                <div className="flex items-center justify-between gap-2 text-xs">
                  <span className="truncate font-medium text-[#242424]">{t.name}</span>
                  {t.status === 'done' ? (
                    <CheckCircle2 className="h-4 w-4 shrink-0 text-emerald-600" />
                  ) : t.status === 'error' ? (
                    <AlertCircle className="h-4 w-4 shrink-0 text-rose-600" />
                  ) : (
                    <span className="shrink-0 text-[#616161]">{t.progress}%</span>
                  )}
                </div>
                {t.status === 'error' ? (
                  <p className="text-[11px] text-rose-600">{t.error}</p>
                ) : (
                  <div className="h-1 w-full overflow-hidden rounded-full bg-[#EDEBE9]">
                    <div
                      className={`h-full transition-all ${
                        t.status === 'done' ? 'bg-emerald-600' : 'bg-[#5B5FC7]'
                      }`}
                      style={{ width: `${t.progress}%` }}
                    />
                  </div>
                )}
              </div>
            ))}
          </div>
        </div>
      )}
    </>
  );
}
