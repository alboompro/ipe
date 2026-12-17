import { KindBadge } from "@/components/kind-badge.tsx"
import { ShortId } from "@/components/short-id.tsx"
import { Badge } from "@/components/ui/badge.tsx"
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card.tsx"
import { ScrollArea } from "@/components/ui/scroll-area.tsx"
import { Skeleton } from "@/components/ui/skeleton.tsx"
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table.tsx"
import { formatClock, formatNumber } from "@/lib/time.ts"
import { cn } from "@/lib/utils.ts"
import type {
  ChannelSummary,
  ConnectionInfo,
  ErrorEvent,
  Overview,
} from "@/types.ts"

export function OverviewView({
  overview,
  appId,
  channels,
  connections,
  recentErrors,
}: {
  overview: Overview | null
  appId: string
  channels: ChannelSummary[] | null
  connections: ConnectionInfo[] | null
  recentErrors: ErrorEvent[] | null
}) {
  if (!overview) return <OverviewSkeleton />

  const app = overview.apps.find((item) => item.app_id === appId)
  const channelCount = app?.channels ?? 0
  const connectionCount = app?.connections ?? 0

  return (
    <div className="flex flex-col gap-6">
      <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
        <StatCard label="Canais abertos" value={channelCount} />
        <StatCard label="Conexões" value={connectionCount} />
        <StatCard
          label="Mensagens no último minuto"
          value={overview.messages_last_minute}
        />
        <StatCard
          label="Erros no último minuto"
          value={overview.errors_last_minute}
          rose={overview.errors_last_minute > 0}
        />
      </div>

      {overview.dropped > 0 ? (
        <p className="text-sm text-muted-foreground">
          {droppedLabel(overview.dropped)}
        </p>
      ) : null}

      <div className="grid gap-4 lg:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle>Canais mais ocupados</CardTitle>
          </CardHeader>
          <CardContent>
            <BusyChannels channels={channels} />
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>Erros recentes</CardTitle>
          </CardHeader>
          <CardContent>
            <RecentErrors errors={recentErrors} />
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader>
          <CardTitle>Quem está conectado</CardTitle>
        </CardHeader>
        <CardContent>
          <ConnectionList connections={connections} />
        </CardContent>
      </Card>
    </div>
  )
}

function StatCard({
  label,
  value,
  rose = false,
}: {
  label: string
  value: number
  rose?: boolean
}) {
  return (
    <Card className={cn(rose && "bg-rose-400/10 ring-rose-400/25")}>
      <CardHeader>
        <CardDescription>{label}</CardDescription>
        <CardTitle
          className={cn(
            "text-3xl tracking-tight tabular-nums",
            rose && "text-rose-200"
          )}
        >
          {formatNumber(value)}
        </CardTitle>
      </CardHeader>
    </Card>
  )
}

function droppedLabel(count: number): string {
  if (count === 1) return "1 evento descartado porque o buffer encheu"
  return `${formatNumber(count)} eventos descartados porque o buffer encheu`
}

function BusyChannels({ channels }: { channels: ChannelSummary[] | null }) {
  if (!channels) return <Skeleton className="h-24 w-full" />
  if (channels.length === 0) {
    return <p className="text-sm text-muted-foreground">Nenhum canal aberto</p>
  }

  const busiest = [...channels]
    .sort((a, b) => b.subscribers - a.subscribers)
    .slice(0, 5)
  const max = busiest[0]?.subscribers ?? 0

  return (
    <div className="flex flex-col gap-4">
      {busiest.map((channel) => {
        const width = max > 0 ? (channel.subscribers / max) * 100 : 0
        return (
          <div
            key={channel.id}
            className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-3"
          >
            <div className="min-w-0">
              <div className="mb-1.5 flex min-w-0 items-center gap-2">
                <span className="truncate font-mono text-xs">{channel.id}</span>
                <KindBadge kind={channel.kind} />
              </div>
              <div className="h-1.5 overflow-hidden rounded-full bg-muted">
                <div
                  className="h-full rounded-full bg-accent"
                  style={{ width: `${width}%` }}
                />
              </div>
            </div>
            <span className="text-sm text-muted-foreground tabular-nums">
              {formatNumber(channel.subscribers)}
            </span>
          </div>
        )
      })}
    </div>
  )
}

function RecentErrors({ errors }: { errors: ErrorEvent[] | null }) {
  if (!errors) return <Skeleton className="h-24 w-full" />
  const latest = [...errors]
    .sort((a, b) => Date.parse(b.timestamp) - Date.parse(a.timestamp))
    .slice(0, 5)
  if (latest.length === 0) {
    return <p className="text-sm text-muted-foreground">Nenhum erro recente</p>
  }

  return (
    <div className="flex flex-col">
      {latest.map((error) => {
        const context = [error.channel, error.socket_id].filter(Boolean)
        return (
          <div
            key={error.id}
            className="flex flex-col gap-0.5 border-b border-border py-2 last:border-0"
          >
            <div className="flex items-baseline justify-between gap-3">
              <span className="text-sm">{error.message}</span>
              <time
                dateTime={error.timestamp}
                className="shrink-0 font-mono text-xs text-muted-foreground tabular-nums"
              >
                {formatClock(error.timestamp)}
              </time>
            </div>
            {context.length > 0 ? (
              <p className="truncate text-xs text-muted-foreground">
                {context.join(" · ")}
              </p>
            ) : null}
          </div>
        )
      })}
    </div>
  )
}

function ConnectionList({
  connections,
}: {
  connections: ConnectionInfo[] | null
}) {
  if (!connections) return <Skeleton className="h-24 w-full" />
  if (connections.length === 0) {
    return (
      <p className="text-sm text-muted-foreground">Nenhuma conexão aberta</p>
    )
  }

  return (
    <ScrollArea className="max-h-80">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead>Socket</TableHead>
            <TableHead>Instância</TableHead>
            <TableHead>Canais</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {connections.map((connection) => (
            <TableRow key={connection.socket_id}>
              <TableCell className="font-mono text-xs">
                {connection.socket_id}
              </TableCell>
              <TableCell>
                <ShortId id={connection.instance_id} />
              </TableCell>
              <TableCell className="whitespace-normal">
                <div className="flex flex-wrap gap-1">
                  {connection.channels.length === 0 ? (
                    <span className="text-xs text-muted-foreground">—</span>
                  ) : (
                    connection.channels.map((channel) => (
                      <Badge
                        key={channel}
                        variant="outline"
                        className="font-mono"
                      >
                        {channel}
                      </Badge>
                    ))
                  )}
                </div>
              </TableCell>
            </TableRow>
          ))}
        </TableBody>
      </Table>
    </ScrollArea>
  )
}

function OverviewSkeleton() {
  return (
    <div className="grid gap-3 sm:grid-cols-2 xl:grid-cols-4">
      {Array.from({ length: 4 }, (_, index) => (
        <Skeleton key={index} className="h-24 rounded-xl" />
      ))}
    </div>
  )
}
