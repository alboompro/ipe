import { useEffect, useRef, useState } from "react"
import { XIcon } from "lucide-react"

import { KindBadge } from "@/components/kind-badge.tsx"
import { ShortId } from "@/components/short-id.tsx"
import { Badge } from "@/components/ui/badge.tsx"
import { Button } from "@/components/ui/button.tsx"
import { ScrollArea } from "@/components/ui/scroll-area.tsx"
import {
  Sheet,
  SheetClose,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet.tsx"
import { Skeleton } from "@/components/ui/skeleton.tsx"
import { fetchChannelDetail, fetchMessages, isAbort } from "@/lib/api.ts"
import { sampleDetails, sampleMessages } from "@/lib/sample.ts"
import { byNewest, formatNumber, formatRelative } from "@/lib/time.ts"
import type { ChannelDetail, Message } from "@/types.ts"

const POLL_MS = 2000

export function ChannelSheet({
  appId,
  channelId,
  kind,
  subscribers,
  open,
  onOpenChange,
  usingSample,
}: {
  appId: string
  channelId: string | null
  kind: string
  subscribers: number
  open: boolean
  onOpenChange: (open: boolean) => void
  usingSample: boolean
}) {
  const [detail, setDetail] = useState<ChannelDetail | null>(null)
  const [messages, setMessages] = useState<Message[] | null>(null)
  const [loading, setLoading] = useState(false)
  const [now, setNow] = useState(() => Date.now())
  const kindRef = useRef(kind)
  const subscribersRef = useRef(subscribers)
  kindRef.current = kind
  subscribersRef.current = subscribers

  useEffect(() => {
    const timer = window.setInterval(() => setNow(Date.now()), 1000)
    return () => window.clearInterval(timer)
  }, [])

  useEffect(() => {
    if (!open || !channelId) return

    if (usingSample) {
      setDetail(
        sampleDetails[channelId] ?? {
          id: channelId,
          kind: kindRef.current,
          subscribers: subscribersRef.current,
          members: [],
        }
      )
      setMessages(
        sampleMessages.filter(
          (message) => message.channel === channelId && message.app_id === appId
        )
      )
      setLoading(false)
      return
    }

    const controller = new AbortController()
    let stopped = false
    let timer = 0
    let received = false
    setLoading(true)
    setDetail(null)
    setMessages(null)

    const tick = async () => {
      try {
        const [nextDetail, nextMessages] = await Promise.all([
          fetchChannelDetail(appId, channelId, controller.signal),
          fetchMessages(
            { appId, channel: channelId, limit: 20 },
            controller.signal
          ),
        ])
        if (stopped) return
        received = true
        setDetail(nextDetail)
        setMessages(nextMessages)
        setLoading(false)
      } catch (error) {
        if (isAbort(error) || stopped) return
        if (!received) {
          setDetail({
            id: channelId,
            kind: kindRef.current,
            subscribers: subscribersRef.current,
            members: [],
          })
          setMessages([])
        }
        setLoading(false)
      }
      if (!stopped) timer = window.setTimeout(() => void tick(), POLL_MS)
    }

    void tick()
    return () => {
      stopped = true
      controller.abort()
      window.clearTimeout(timer)
    }
  }, [appId, channelId, open, usingSample])

  const shown = detail
  const memberCount = shown?.subscribers ?? subscribers

  return (
    <Sheet open={open} onOpenChange={onOpenChange}>
      <SheetContent
        showCloseButton={false}
        className="data-[side=right]:sm:max-w-md"
      >
        <SheetHeader className="pr-12">
          <div className="flex flex-wrap items-center gap-2">
            <SheetTitle className="break-all">
              {channelId ?? "Canal"}
            </SheetTitle>
            {channelId ? <KindBadge kind={shown?.kind ?? kind} /> : null}
          </div>
          <SheetDescription>
            {memberCount === 1
              ? "1 inscrito"
              : `${formatNumber(memberCount)} inscritos`}
          </SheetDescription>
        </SheetHeader>
        <SheetClose
          render={
            <Button
              variant="ghost"
              size="icon-sm"
              className="absolute top-3 right-3"
            />
          }
        >
          <XIcon />
          <span className="sr-only">Fechar</span>
        </SheetClose>
        <ScrollArea className="h-[calc(100svh-9rem)] px-4 pb-4">
          {loading && !shown ? (
            <div className="flex flex-col gap-3">
              <Skeleton className="h-4 w-2/3" />
              <Skeleton className="h-4 w-1/2" />
              <Skeleton className="h-24 w-full" />
            </div>
          ) : (
            <div className="flex flex-col gap-6">
              <section className="flex flex-col gap-2">
                <h3 className="text-sm font-medium">Inscritos</h3>
                {shown && shown.members.length > 0 ? (
                  <ul className="flex flex-col">
                    {shown.members.map((member) => (
                      <li
                        key={member.socket_id}
                        className="flex items-start justify-between gap-3 border-b border-border py-2 last:border-0"
                      >
                        <div className="min-w-0">
                          <div className="font-mono text-xs">
                            {member.socket_id}
                          </div>
                          <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-xs text-muted-foreground">
                            {member.user_id ? (
                              <span>usuário {member.user_id}</span>
                            ) : null}
                            <span className="inline-flex items-center gap-1">
                              instância <ShortId id={member.instance_id} />
                            </span>
                          </div>
                        </div>
                        <time
                          dateTime={member.subscribed_at}
                          className="shrink-0 text-xs text-muted-foreground"
                        >
                          {formatRelative(member.subscribed_at, now)}
                        </time>
                      </li>
                    ))}
                  </ul>
                ) : (
                  <p className="text-sm text-muted-foreground">
                    Ninguém neste canal
                  </p>
                )}
              </section>
              <section className="flex flex-col gap-2">
                <h3 className="text-sm font-medium">Mensagens</h3>
                {messages && messages.length > 0 ? (
                  <ul className="flex flex-col gap-3">
                    {byNewest(messages).map((message) => (
                      <li key={message.id} className="min-w-0">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="font-mono text-xs break-all">
                            {message.event}
                          </span>
                          <Badge variant="outline">{message.source}</Badge>
                          <span className="text-xs text-muted-foreground">
                            {formatNumber(message.local_count)} local ·{" "}
                            {formatNumber(message.remote_count)} remotos
                          </span>
                          {message.ok ? null : (
                            <Badge variant="destructive">falhou</Badge>
                          )}
                        </div>
                        {!message.ok && message.error ? (
                          <p className="mt-1 text-xs text-destructive">
                            {message.error}
                          </p>
                        ) : null}
                        {message.preview ? (
                          <p className="mt-1 text-xs break-all text-muted-foreground">
                            {message.preview}
                          </p>
                        ) : null}
                      </li>
                    ))}
                  </ul>
                ) : (
                  <p className="text-sm text-muted-foreground">
                    Nenhuma mensagem recente
                  </p>
                )}
              </section>
            </div>
          )}
        </ScrollArea>
      </SheetContent>
    </Sheet>
  )
}
