import { Loader2 } from "lucide-react";

export default function Loading() {
  return (
    <div className="flex justify-center">
      <Loader2 size={24} className="animate-spin text-muted-foreground" />
    </div>
  );
}
