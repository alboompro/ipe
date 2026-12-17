import { useMemo, useState } from "react"

import { KindBadge } from "@/components/kind-badge.tsx"
import { Input } from "@/components/ui/input.tsx"
import { Skeleton } from "@/components/ui/skeleton.tsx"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table.tsx"
import { formatNumber } from "@/lib/time.ts"
import type { ChannelSummary } from "@/types.ts"
import { ChannelSheet } from "@/views/channel-sheet.tsx"

export function ChannelsView({
  appId,
  channels,
  usingSample,
}: {
  appId: string
  channels: ChannelSummary[] | null
  usingSample: boolean
}) {
  const [query, setQuery] = useState("")
  const [openId, setOpenId] = useState<string | null>(null)

  const filtered = useMemo(() => {
    if (!channels) return []
    const needle = query.trim().toLowerCase()
    if (!needle) return channels
    return channels.filter((channel) =>
      channel.id.toLowerCase().includes(needle)
    )
  }, [channels, query])

  const selected = channels?.find((channel) => channel.id === openId) ?? null

  return (
    <div className="flex flex-col gap-4">
      <Input
        value={query}
        onChange={(event) => setQuery(event.target.value)}
        placeholder="Buscar canal"
        aria-label="Buscar canal"
        className="max-w-sm"
      />
      {channels === null ? (
        <div className="flex flex-col gap-2">
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
        </div>
      ) : filtered.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {channels.length === 0
            ? "Nenhum canal aberto"
            : "Nenhum canal encontrado"}
        </p>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>Canal</TableHead>
              <TableHead>Tipo</TableHead>
              <TableHead className="text-right">Inscritos</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {filtered.map((channel) => (
              <TableRow
                key={channel.id}
                className="cursor-pointer"
                data-state={openId === channel.id ? "selected" : undefined}
                tabIndex={0}
                onClick={() => setOpenId(channel.id)}
                onKeyDown={(event) => {
                  if (event.key === "Enter" || event.key === " ") {
                    event.preventDefault()
                    setOpenId(channel.id)
                  }
                }}
              >
                <TableCell className="font-mono text-xs">
                  {channel.id}
                </TableCell>
                <TableCell>
                  <KindBadge kind={channel.kind} />
                </TableCell>
                <TableCell className="text-right tabular-nums">
                  {formatNumber(channel.subscribers)}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      <ChannelSheet
        appId={appId}
        channelId={selected?.id ?? openId}
        kind={selected?.kind ?? ""}
        subscribers={selected?.subscribers ?? 0}
        open={openId !== null}
        onOpenChange={(next) => {
          if (!next) setOpenId(null)
        }}
        usingSample={usingSample}
      />
    </div>
  )
}
