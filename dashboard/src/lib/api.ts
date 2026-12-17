import type {
  ChannelDetail,
  ChannelSummary,
  ConnectionInfo,
  ErrorEvent,
  Message,
  Overview,
} from "@/types.ts"

export function isAbort(error: unknown): boolean {
  return (
    typeof error === "object" &&
    error !== null &&
    "name" in error &&
    error.name === "AbortError"
  )
}

function asArray<T>(value: T[] | null | undefined): T[] {
  return Array.isArray(value) ? value : []
}

async function fetchJson<T>(path: string, signal?: AbortSignal): Promise<T> {
  const response = await fetch(path, { cache: "no-store", signal })
  if (!response.ok) {
    throw new Error(`HTTP ${response.status}`)
  }
  return (await response.json()) as T
}

export function normalizeOverview(raw: Overview | null | undefined): Overview {
  return {
    instance_id: raw?.instance_id ?? "",
    apps: asArray(raw?.apps).map((app) => ({
      app_id: app.app_id ?? "",
      name: app.name ?? "",
      channels: app.channels ?? 0,
      connections: app.connections ?? 0,
    })),
    messages_last_minute: raw?.messages_last_minute ?? 0,
    errors_last_minute: raw?.errors_last_minute ?? 0,
    dropped: raw?.dropped ?? 0,
  }
}

export function normalizeChannel(raw: ChannelSummary): ChannelSummary {
  return {
    id: raw.id ?? "",
    kind: raw.kind ?? "public",
    subscribers: raw.subscribers ?? 0,
  }
}

export function normalizeDetail(raw: ChannelDetail): ChannelDetail {
  return {
    id: raw.id ?? "",
    kind: raw.kind ?? "public",
    subscribers: raw.subscribers ?? 0,
    members: asArray(raw.members).map((member) => ({
      socket_id: member.socket_id ?? "",
      instance_id: member.instance_id ?? "",
      user_id: member.user_id || undefined,
      subscribed_at: member.subscribed_at ?? "",
    })),
  }
}

export function normalizeConnection(raw: ConnectionInfo): ConnectionInfo {
  return {
    socket_id: raw.socket_id ?? "",
    instance_id: raw.instance_id ?? "",
    created_at: raw.created_at ?? "",
    channels: asArray(raw.channels),
  }
}

export function normalizeMessage(raw: Message): Message {
  const sockets = asArray(raw.local_sockets)
  return {
    id: raw.id ?? "",
    timestamp: raw.timestamp ?? "",
    app_id: raw.app_id ?? "",
    channel: raw.channel ?? "",
    event: raw.event ?? "",
    source: raw.source ?? "",
    instance_id: raw.instance_id ?? "",
    local_sockets: sockets,
    local_count:
      typeof raw.local_count === "number" ? raw.local_count : sockets.length,
    remote_count: raw.remote_count ?? 0,
    remote_fanout: raw.remote_fanout === true,
    ok: raw.ok !== false,
    error: raw.error || undefined,
    preview: raw.preview || undefined,
  }
}

export function normalizeError(raw: ErrorEvent): ErrorEvent {
  return {
    id: raw.id ?? "",
    timestamp: raw.timestamp ?? "",
    message: raw.message ?? "",
    app_id: raw.app_id || undefined,
    channel: raw.channel || undefined,
    socket_id: raw.socket_id || undefined,
    instance_id: raw.instance_id || undefined,
    error: raw.error || undefined,
  }
}

export function parsePayload<T>(data: unknown): T | null {
  if (typeof data !== "string" || data.length === 0) return null
  try {
    return JSON.parse(data) as T
  } catch {
    return null
  }
}

export async function fetchOverview(signal?: AbortSignal): Promise<Overview> {
  const raw = await fetchJson<Overview | null>("/api/overview", signal)
  return normalizeOverview(raw)
}

export async function fetchChannels(
  appId: string,
  signal?: AbortSignal
): Promise<ChannelSummary[]> {
  const query = new URLSearchParams({ app_id: appId })
  const raw = await fetchJson<ChannelSummary[] | null>(
    `/api/channels?${query}`,
    signal
  )
  return asArray(raw).map(normalizeChannel)
}

export async function fetchChannelDetail(
  appId: string,
  channelId: string,
  signal?: AbortSignal
): Promise<ChannelDetail> {
  const query = new URLSearchParams({ app_id: appId })
  const raw = await fetchJson<ChannelDetail>(
    `/api/channels/${encodeURIComponent(channelId)}?${query}`,
    signal
  )
  return normalizeDetail(raw)
}

export async function fetchConnections(
  appId: string,
  signal?: AbortSignal
): Promise<ConnectionInfo[]> {
  const query = new URLSearchParams({ app_id: appId })
  const raw = await fetchJson<ConnectionInfo[] | null>(
    `/api/connections?${query}`,
    signal
  )
  return asArray(raw).map(normalizeConnection)
}

export async function fetchMessages(
  params: { appId?: string; channel?: string; limit?: number },
  signal?: AbortSignal
): Promise<Message[]> {
  const query = new URLSearchParams()
  if (params.appId) query.set("app_id", params.appId)
  if (params.channel) query.set("channel", params.channel)
  if (params.limit !== undefined) query.set("limit", String(params.limit))
  const suffix = query.size > 0 ? `?${query}` : ""
  const raw = await fetchJson<Message[] | null>(
    `/api/messages${suffix}`,
    signal
  )
  return asArray(raw).map(normalizeMessage)
}

export async function fetchErrors(
  limit: number,
  signal?: AbortSignal
): Promise<ErrorEvent[]> {
  const raw = await fetchJson<ErrorEvent[] | null>(
    `/api/errors?limit=${limit}`,
    signal
  )
  return asArray(raw).map(normalizeError)
}
