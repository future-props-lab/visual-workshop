import { File } from "lucide-react";

export function FileEmptyState({ label }: { label: string }) {
  return (
    <div className="file-empty">
      <File aria-hidden />
      <strong>{label}</strong>
    </div>
  );
}
