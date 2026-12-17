import { useState } from "react"

import { Separator } from "@/components/ui/separator.tsx"
import {
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from "@/components/ui/tabs.tsx"
import { useObserve } from "@/hooks/use-observe.ts"
import { cn } from "@/lib/utils.ts"
import { ChannelsView } from "@/views/channels-view.tsx"
import { LiveView } from "@/views/live-view.tsx"
import { OverviewView } from "@/views/overview-view.tsx"

type TabId = "overview" | "channels" | "live"

export default function App() {
  const observe = useObserve()
  const [tab, setTab] = useState<TabId>("overview")

  return (
    <div className="min-h-svh">
      <div className="mx-auto flex w-full max-w-[1120px] flex-col gap-6 px-5 py-6 sm:px-8">
        <header className="flex flex-wrap items-center gap-x-4 gap-y-3">
          <div className="flex items-baseline gap-3">
            <h1 className="ipe-wordmark text-2xl font-semibold tracking-tight">
              Ipê
            </h1>
            <p className="text-sm text-muted-foreground">observabilidade</p>
          </div>
          <div className="ml-auto flex items-center gap-3">
            <AppSelect
              apps={observe.apps}
              value={observe.appId}
              onChange={observe.setAppId}
            />
            <LiveDot connected={observe.streamConnected} />
          </div>
        </header>
        <Separator />
        {observe.usingSample ? (
          <p
            role="status"
            className="rounded-lg border border-border bg-muted/40 px-3 py-2 text-sm text-muted-foreground"
          >
            API indisponível — mostrando um exemplo
          </p>
        ) : null}
        {observe.stale ? (
          <p role="status" className="text-xs text-muted-foreground">
            sem atualização
          </p>
        ) : null}
        <Tabs
          value={tab}
          onValueChange={(value) => {
            if (
              value === "overview" ||
              value === "channels" ||
              value === "live"
            ) {
              setTab(value)
            }
          }}
        >
          <TabsList>
            <TabsTrigger value="overview">Visão geral</TabsTrigger>
            <TabsTrigger value="channels">Canais</TabsTrigger>
            <TabsTrigger value="live">Ao vivo</TabsTrigger>
          </TabsList>
          <TabsContent value="overview">
            <OverviewView
              overview={observe.overview}
              appId={observe.appId}
              channels={observe.channels}
              connections={observe.connections}
              recentErrors={observe.recentErrors}
            />
          </TabsContent>
          <TabsContent value="channels">
            <ChannelsView
              appId={observe.appId}
              channels={observe.channels}
              usingSample={observe.usingSample}
            />
          </TabsContent>
          <TabsContent value="live">
            <LiveView
              key={observe.usingSample ? "sample" : "live"}
              messages={observe.messages}
              errors={observe.errors}
            />
          </TabsContent>
        </Tabs>
      </div>
    </div>
  )
}

function AppSelect({
  apps,
  value,
  onChange,
}: {
  apps: { app_id: string; name: string }[]
  value: string
  onChange: (appId: string) => void
}) {
  if (apps.length === 0) return null
  if (apps.length === 1) {
    return <span className="text-sm">{apps[0]?.name}</span>
  }

  return (
    <select
      aria-label="Aplicação"
      value={value}
      onChange={(event) => onChange(event.target.value)}
      className="h-8 rounded-lg border border-input bg-input/30 px-2.5 text-sm outline-none focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50"
    >
      {apps.map((app) => (
        <option key={app.app_id} value={app.app_id}>
          {app.name}
        </option>
      ))}
    </select>
  )
}

function LiveDot({ connected }: { connected: boolean }) {
  return (
    <span
      className="inline-flex items-center"
      title={connected ? "conectado" : "desconectado"}
    >
      <span
        aria-hidden="true"
        className={cn(
          "size-2 rounded-full",
          connected ? "bg-accent" : "bg-muted-foreground/40"
        )}
      />
      <span className="sr-only">
        {connected
          ? "fluxo de eventos conectado"
          : "fluxo de eventos desconectado"}
      </span>
    </span>
  )
}
