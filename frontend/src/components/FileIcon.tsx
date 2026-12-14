import {
  File,
  FileArchive,
  FileCode,
  FileImage,
  FileSpreadsheet,
  FileText,
  Clapperboard,
  Music,
} from 'lucide-react';

export function FileIcon({
  mimeType,
  filename,
  className = 'h-5 w-5',
}: {
  mimeType?: string;
  filename: string;
  className?: string;
}) {
  const lower = filename.toLowerCase();
  const mime = (mimeType ?? '').toLowerCase();

  if (mime.startsWith('image/') || /\.(png|jpe?g|gif|webp|svg)$/.test(lower)) {
    return <FileImage className={`${className} text-[#8764B8]`} />;
  }
  if (mime.startsWith('video/') || /\.(mp4|mov|webm|mkv)$/.test(lower)) {
    return <Clapperboard className={`${className} text-[#C43E1C]`} />;
  }
  if (mime.startsWith('audio/') || /\.(mp3|wav|ogg|flac)$/.test(lower)) {
    return <Music className={`${className} text-[#C239B3]`} />;
  }
  if (/\.(zip|tar|gz|bz2|7z|rar)$/.test(lower)) {
    return <FileArchive className={`${className} text-[#CA5010]`} />;
  }
  if (/\.(csv|xlsx?|ods)$/.test(lower)) {
    return <FileSpreadsheet className={`${className} text-[#107C41]`} />;
  }
  if (/\.(ts|tsx|js|jsx|go|py|rs|java|json|yaml|yml|sql|sh|html|css)$/.test(lower)) {
    return <FileCode className={`${className} text-[#0078D4]`} />;
  }
  if (/\.(pdf)$/.test(lower) || mime.includes('pdf')) {
    return <FileText className={`${className} text-[#D13438]`} />;
  }
  if (mime.startsWith('text/') || /\.(docx?|txt|md|rtf)$/.test(lower)) {
    return <FileText className={`${className} text-[#185ABD]`} />;
  }
  return <File className={`${className} text-[#616161]`} />;
}
