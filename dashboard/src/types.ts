export type AppStat = {
  app_id: string
  name: string
  channels: number
  connections: number
}

export type Overview = {
  instance_id: string
  apps: AppStat[]
  messages_last_minute: number
  errors_last_minute: number
  dropped: number
}

export type ChannelSummary = {
  id: string
  kind: "public" | "private" | "presence" | string
  subscribers: number
}

export type Member = {
  socket_id: string
  instance_id: string
  user_id?: string
  subscribed_at: string
}

export type ChannelDetail = {
  id: string
  kind: string
  subscribers: number
  members: Member[]
}

export type ConnectionInfo = {
  socket_id: string
  instance_id: string
  created_at: string
  channels: string[]
}

export type Message = {
  id: string
  timestamp: string
  app_id: string
  channel: string
  event: string
  source: "api" | "client" | string
  instance_id: string
  local_sockets: string[]
  local_count: number
  remote_count: number
  remote_fanout: boolean
  ok: boolean
  error?: string
  preview?: string
}

export type ErrorEvent = {
  id: string
  timestamp: string
  message: string
  app_id?: string
  channel?: string
  socket_id?: string
  instance_id?: string
  error?: string
}
