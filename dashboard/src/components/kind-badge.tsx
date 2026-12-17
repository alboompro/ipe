import { Badge } from "@/components/ui/badge.tsx"

export function KindBadge({ kind }: { kind: string }) {
  const label =
    kind === "public"
      ? "público"
      : kind === "private"
        ? "privado"
        : kind === "presence"
          ? "presença"
          : kind

  if (kind === "presence") {
    return <Badge className="bg-accent text-accent-foreground">{label}</Badge>
  }

  if (kind === "private") {
    return <Badge>{label}</Badge>
  }

  return <Badge variant="secondary">{label}</Badge>
}
