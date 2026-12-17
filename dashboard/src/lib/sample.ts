import type {
  ChannelDetail,
  ChannelSummary,
  ConnectionInfo,
  ErrorEvent,
  Message,
  Overview,
} from "@/types.ts"

const minute = 60 * 1000
const now = Date.now()

function ago(ms: number): string {
  return new Date(now - ms).toISOString()
}

const instanceA = "ipe-7f3a9c2e1b4d8a01"
const instanceB = "ipe-91c0de44ab7712f6"

export const sampleOverview: Overview = {
  instance_id: instanceA,
  apps: [{ app_id: "galeria", name: "Galeria", channels: 2, connections: 2 }],
  messages_last_minute: 3,
  errors_last_minute: 1,
  dropped: 0,
}

export const sampleChannels: ChannelSummary[] = [
  { id: "presence-gallery-42", kind: "presence", subscribers: 2 },
  { id: "private-order-18", kind: "private", subscribers: 1 },
]

export const sampleDetails: Record<string, ChannelDetail> = {
  "presence-gallery-42": {
    id: "presence-gallery-42",
    kind: "presence",
    subscribers: 2,
    members: [
      {
        socket_id: "482193.1001",
        instance_id: instanceA,
        user_id: "ana",
        subscribed_at: ago(2 * minute),
      },
      {
        socket_id: "482193.1002",
        instance_id: instanceB,
        subscribed_at: ago(45 * 1000),
      },
    ],
  },
  "private-order-18": {
    id: "private-order-18",
    kind: "private",
    subscribers: 1,
    members: [
      {
        socket_id: "482193.1001",
        instance_id: instanceA,
        user_id: "ana",
        subscribed_at: ago(90 * 1000),
      },
    ],
  },
}

export const sampleConnections: ConnectionInfo[] = [
  {
    socket_id: "482193.1001",
    instance_id: instanceA,
    created_at: ago(5 * minute),
    channels: ["presence-gallery-42", "private-order-18"],
  },
  {
    socket_id: "482193.1002",
    instance_id: instanceB,
    created_at: ago(50 * 1000),
    channels: ["presence-gallery-42"],
  },
]

export const sampleMessages: Message[] = [
  {
    id: "msg-client-1",
    timestamp: ago(12 * 1000),
    app_id: "galeria",
    channel: "presence-gallery-42",
    event: "client-cursor",
    source: "client",
    instance_id: instanceA,
    local_sockets: ["482193.1001", "482193.1002"],
    local_count: 2,
    remote_count: 0,
    remote_fanout: false,
    ok: true,
    preview: '{"x":120,"y":40}',
  },
  {
    id: "msg-api-1",
    timestamp: ago(28 * 1000),
    app_id: "galeria",
    channel: "private-order-18",
    event: "order-updated",
    source: "api",
    instance_id: instanceA,
    local_sockets: ["482193.1001"],
    local_count: 1,
    remote_count: 2,
    remote_fanout: true,
    ok: true,
    preview: '{"status":"pago"}',
  },
  {
    id: "msg-fail-1",
    timestamp: ago(40 * 1000),
    app_id: "galeria",
    channel: "presence-gallery-42",
    event: "photo-ready",
    source: "api",
    instance_id: instanceB,
    local_sockets: [],
    local_count: 0,
    remote_count: 2,
    remote_fanout: false,
    ok: false,
    error: "publicação no redis falhou",
    preview: '{"photo_id":42}',
  },
]

export const sampleErrors: ErrorEvent[] = [
  {
    id: "err-1",
    timestamp: ago(40 * 1000),
    message: "falha ao publicar evento",
    app_id: "galeria",
    channel: "presence-gallery-42",
    socket_id: "482193.1002",
    instance_id: instanceB,
    error: "publicação no redis falhou",
  },
]
