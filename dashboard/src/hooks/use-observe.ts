import { useEffect, useState } from "react"

import {
  fetchChannels,
  fetchConnections,
  fetchErrors,
  fetchMessages,
  fetchOverview,
  isAbort,
  normalizeError,
  normalizeMessage,
  parsePayload,
} from "@/lib/api.ts"
import {
  sampleChannels,
  sampleConnections,
  sampleErrors,
  sampleMessages,
  sampleOverview,
} from "@/lib/sample.ts"
import type {
  AppStat,
  ChannelSummary,
  ConnectionInfo,
  ErrorEvent,
  Message,
  Overview,
} from "@/types.ts"

const POLL_MS = 2000
const STREAM_RETRY_MS = 5000
const MESSAGE_CAP = 200
const ERROR_CAP = 200
const APP_STORAGE_KEY = "ipe.dashboard.appId"

export type DashboardMode = "loading" | "sample" | "live"

type Timed = { id: string; timestamp: string }

function readStoredAppId(): string {
  try {
    return sessionStorage.getItem(APP_STORAGE_KEY) ?? ""
  } catch {
    return ""
  }
}

function pickAppId(apps: AppStat[], current: string): string {
  if (current && apps.some((app) => app.app_id === current)) return current
  const stored = readStoredAppId()
  if (stored && apps.some((app) => app.app_id === stored)) return stored
  return apps[0]?.app_id ?? ""
}

function timestampValue(iso: string): number {
  const value = Date.parse(iso)
  return Number.isNaN(value) ? 0 : value
}

function mergeById<T extends Timed>(
  prev: T[],
  incoming: T[],
  cap: number
): T[] {
  const map = new Map<string, T>()
  for (const item of incoming) {
    if (item.id) map.set(item.id, item)
  }
  for (const item of prev) {
    if (item.id && !map.has(item.id)) map.set(item.id, item)
  }
  return [...map.values()]
    .sort((a, b) => timestampValue(b.timestamp) - timestampValue(a.timestamp))
    .slice(0, cap)
}

export function useObserve() {
  const [mode, setMode] = useState<DashboardMode>("loading")
  const [overview, setOverview] = useState<Overview | null>(null)
  const [channels, setChannels] = useState<ChannelSummary[] | null>(null)
  const [connections, setConnections] = useState<ConnectionInfo[] | null>(null)
  const [recentErrors, setRecentErrors] = useState<ErrorEvent[] | null>(null)
  const [messages, setMessages] = useState<Message[]>([])
  const [errors, setErrors] = useState<ErrorEvent[]>([])
  const [selectedAppId, setSelectedAppId] = useState("")
  const [streamConnected, setStreamConnected] = useState(false)
  const [staleOverview, setStaleOverview] = useState(false)
  const [staleLists, setStaleLists] = useState(false)
  const [staleErrors, setStaleErrors] = useState(false)

  useEffect(() => {
    const controller = new AbortController()
    let stopped = false
    let timer = 0
    let seenSuccess = false

    const tick = async () => {
      try {
        const data = await fetchOverview(controller.signal)
        if (stopped) return
        seenSuccess = true
        setOverview(data)
        setMode("live")
        setStaleOverview(false)
        setSelectedAppId((current) => pickAppId(data.apps, current))
      } catch (error) {
        if (isAbort(error) || stopped) return
        if (!seenSuccess) {
          setMode("sample")
        } else {
          setStaleOverview(true)
        }
      }
      if (!stopped) timer = window.setTimeout(() => void tick(), POLL_MS)
    }

    void tick()
    return () => {
      stopped = true
      controller.abort()
      window.clearTimeout(timer)
    }
  }, [])

  useEffect(() => {
    if (mode !== "live") return
    if (!selectedAppId) {
      setChannels([])
      setConnections([])
      return
    }
    const controller = new AbortController()
    let stopped = false
    let timer = 0
    setChannels(null)
    setConnections(null)

    const tick = async () => {
      const [channelResult, connectionResult] = await Promise.allSettled([
        fetchChannels(selectedAppId, controller.signal),
        fetchConnections(selectedAppId, controller.signal),
      ])
      if (stopped) return
      const aborted =
        (channelResult.status === "rejected" &&
          isAbort(channelResult.reason)) ||
        (connectionResult.status === "rejected" &&
          isAbort(connectionResult.reason))
      if (aborted) return

      let failed = false
      if (channelResult.status === "fulfilled") {
        setChannels(channelResult.value)
      } else {
        failed = true
        setChannels((current) => current ?? [])
      }
      if (connectionResult.status === "fulfilled") {
        setConnections(connectionResult.value)
      } else {
        failed = true
        setConnections((current) => current ?? [])
      }
      setStaleLists(failed)
      if (!stopped) timer = window.setTimeout(() => void tick(), POLL_MS)
    }

    void tick()
    return () => {
      stopped = true
      controller.abort()
      window.clearTimeout(timer)
    }
  }, [mode, selectedAppId])

  useEffect(() => {
    if (mode !== "live") return
    const controller = new AbortController()
    let stopped = false
    let timer = 0

    const tick = async () => {
      try {
        const data = await fetchErrors(5, controller.signal)
        if (stopped) return
        setRecentErrors(data)
        setStaleErrors(false)
      } catch (error) {
        if (isAbort(error) || stopped) return
        setRecentErrors((current) => current ?? [])
        setStaleErrors(true)
      }
      if (!stopped) timer = window.setTimeout(() => void tick(), POLL_MS)
    }

    void tick()
    return () => {
      stopped = true
      controller.abort()
      window.clearTimeout(timer)
    }
  }, [mode])

  useEffect(() => {
    if (mode !== "live" || !selectedAppId) return
    try {
      sessionStorage.setItem(APP_STORAGE_KEY, selectedAppId)
    } catch {
      // Session storage can be blocked; the selection still lasts this view.
    }
  }, [mode, selectedAppId])

  useEffect(() => {
    let stopped = false
    let source: EventSource | null = null
    let pollTimer = 0
    let retryTimer = 0
    let polling = false

    const stopPoll = () => {
      polling = false
      window.clearTimeout(pollTimer)
    }

    const poll = async () => {
      if (stopped || !polling) return
      try {
        const [nextMessages, nextErrors] = await Promise.all([
          fetchMessages({ limit: 50 }),
          fetchErrors(20),
        ])
        if (stopped || !polling) return
        setMessages((prev) => mergeById(prev, nextMessages, MESSAGE_CAP))
        setErrors((prev) => mergeById(prev, nextErrors, ERROR_CAP))
      } catch {
        // Keep the last real tape if a fallback poll fails.
      }
      if (stopped || !polling) return
      pollTimer = window.setTimeout(() => void poll(), POLL_MS)
    }

    const startPoll = () => {
      if (polling || stopped) return
      polling = true
      void poll()
    }

    const connect = () => {
      if (stopped) return
      window.clearTimeout(retryTimer)
      const stream = new EventSource("/api/stream")
      source = stream
      let handledFailure = false

      const fail = () => {
        if (handledFailure || stopped) return
        handledFailure = true
        stream.close()
        if (source === stream) source = null
        setStreamConnected(false)
        startPoll()
        retryTimer = window.setTimeout(connect, STREAM_RETRY_MS)
      }

      stream.addEventListener("open", () => {
        if (stopped || source !== stream) return
        setStreamConnected(true)
        stopPoll()
      })

      stream.addEventListener("message", (event) => {
        if (!(event instanceof MessageEvent) || stopped) return
        const parsed = parsePayload<Message>(event.data)
        if (!parsed) return
        const message = normalizeMessage(parsed)
        setMessages((prev) => mergeById(prev, [message], MESSAGE_CAP))
      })

      stream.addEventListener("error", (event) => {
        if (
          event instanceof MessageEvent &&
          stream.readyState === EventSource.OPEN
        ) {
          const parsed = parsePayload<ErrorEvent>(event.data)
          if (parsed) {
            const failure = normalizeError(parsed)
            setErrors((prev) => mergeById(prev, [failure], ERROR_CAP))
          }
          return
        }
        fail()
      })
    }

    connect()

    return () => {
      stopped = true
      stopPoll()
      window.clearTimeout(retryTimer)
      source?.close()
      source = null
    }
  }, [])

  const usingSample = mode === "sample"
  const apps = usingSample ? sampleOverview.apps : (overview?.apps ?? [])
  const appId = usingSample
    ? (sampleOverview.apps[0]?.app_id ?? "")
    : selectedAppId

  return {
    mode,
    usingSample,
    stale: mode === "live" && (staleOverview || staleLists || staleErrors),
    streamConnected,
    apps,
    appId,
    setAppId: setSelectedAppId,
    overview: usingSample ? sampleOverview : overview,
    channels: usingSample ? sampleChannels : channels,
    connections: usingSample ? sampleConnections : connections,
    messages: usingSample ? sampleMessages : messages,
    errors: usingSample ? sampleErrors : errors,
    recentErrors: usingSample ? sampleErrors : recentErrors,
  }
}
