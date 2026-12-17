import { useEffect, useRef, useState } from "react"

import { Badge } from "@/components/ui/badge.tsx"
import {
  Card,
  CardContent,
  CardHeader,
  CardTitle,
} from "@/components/ui/card.tsx"
import { ScrollArea } from "@/components/ui/scroll-area.tsx"
import { byNewest, formatClock, formatNumber } from "@/lib/time.ts"
import { cn } from "@/lib/utils.ts"
import type { ErrorEvent, Message } from "@/types.ts"

export function LiveView({
  messages,
  errors,
}: {
  messages: Message[]
  errors: ErrorEvent[]
}) {
  const tape = byNewest(messages)
  const errorLog = byNewest(errors)
  const freshIds = useFreshIds(errorLog.map((error) => error.id))

  return (
    <div className="grid items-start gap-4 lg:grid-cols-[minmax(0,1.7fr)_minmax(16rem,1fr)]">
      <Card>
        <CardHeader>
          <CardTitle>Mensagens</CardTitle>
        </CardHeader>
        <CardContent>
          <ScrollArea className="h-96 lg:h-[min(40rem,calc(100svh-14rem))]">
            {tape.length === 0 ? (
              <p className="text-sm text-muted-foreground">Nenhuma mensagem</p>
            ) : (
              <div className="flex flex-col pr-3">
                {tape.map((message) => (
                  <MessageRow key={message.id} message={message} />
                ))}
              </div>
            )}
          </ScrollArea>
        </CardContent>
      </Card>
      <Card>
        <CardHeader>
          <CardTitle>Erros</CardTitle>
        </CardHeader>
        <CardContent>
          <ScrollArea className="h-96 lg:h-[min(40rem,calc(100svh-14rem))]">
            <div aria-live="polite" aria-relevant="additions" className="pr-3">
              {errorLog.length === 0 ? (
                <p className="text-sm text-muted-foreground">Nenhum erro</p>
              ) : (
                <div className="flex flex-col">
                  {errorLog.map((error) => (
                    <ErrorRow
                      key={error.id}
                      error={error}
                      fresh={freshIds.has(error.id)}
                    />
                  ))}
                </div>
              )}
            </div>
          </ScrollArea>
        </CardContent>
      </Card>
    </div>
  )
}

function MessageRow({ message }: { message: Message }) {
  const sockets = message.local_sockets
  const shown = sockets.slice(0, 4)
  const extra = Math.max(sockets.length, message.local_count) - shown.length

  return (
    <article className="border-b border-border py-2.5 last:border-0">
      <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
        <time
          dateTime={message.timestamp}
          className="font-mono text-xs text-muted-foreground tabular-nums"
        >
          {formatClock(message.timestamp)}
        </time>
        <Badge variant="outline">{message.source}</Badge>
        <span className="font-mono text-xs break-all">{message.event}</span>
        <span className="text-muted-foreground" aria-hidden="true">
          →
        </span>
        <span className="font-mono text-xs break-all">{message.channel}</span>
        <span className="text-xs text-muted-foreground">
          {formatNumber(message.local_count)} neste pod ·{" "}
          {formatNumber(message.remote_count)} em outros
        </span>
        {message.remote_fanout ? <Badge variant="outline">redis</Badge> : null}
        {message.ok ? null : <Badge variant="destructive">falhou</Badge>}
      </div>
      {!message.ok && message.error ? (
        <p className="mt-1 text-xs text-destructive">{message.error}</p>
      ) : null}
      {message.preview ? (
        <p className="mt-1 text-xs break-all text-muted-foreground">
          {message.preview}
        </p>
      ) : null}
      {shown.length > 0 ? (
        <div className="mt-1.5 flex flex-wrap items-center gap-1">
          {shown.map((socketId) => (
            <span
              key={socketId}
              className="rounded-md bg-muted px-1.5 py-0.5 font-mono text-[11px] text-muted-foreground"
            >
              {socketId}
            </span>
          ))}
          {extra > 0 ? (
            <span className="text-xs text-muted-foreground">+{extra}</span>
          ) : null}
        </div>
      ) : null}
    </article>
  )
}

function ErrorRow({ error, fresh }: { error: ErrorEvent; fresh: boolean }) {
  const context = [error.channel, error.socket_id].filter(Boolean)
  return (
    <article
      className={cn(
        "flex flex-col gap-0.5 border-b border-border py-2 last:border-0",
        fresh && "ipe-error-flash rounded-md"
      )}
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
        <p className="text-xs break-all text-muted-foreground">
          {context.join(" · ")}
        </p>
      ) : null}
      {error.error ? (
        <p className="text-xs text-destructive">{error.error}</p>
      ) : null}
    </article>
  )
}

function useFreshIds(ids: string[]): Set<string> {
  const seen = useRef<Set<string> | null>(null)
  const [fresh, setFresh] = useState<Set<string>>(() => new Set())
  const key = ids.join("\0")

  useEffect(() => {
    const next = new Set(key.length === 0 ? [] : key.split("\0"))
    if (seen.current === null) {
      seen.current = next
      return
    }
    const arrived = new Set<string>()
    for (const id of next) {
      if (!seen.current.has(id)) arrived.add(id)
    }
    seen.current = next
    if (arrived.size === 0) {
      setFresh((current) => (current.size === 0 ? current : new Set()))
      return
    }
    setFresh(arrived)
    const timer = window.setTimeout(() => setFresh(new Set()), 1600)
    return () => window.clearTimeout(timer)
  }, [key])

  return fresh
}
