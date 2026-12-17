export function formatNumber(value: number): string {
  return new Intl.NumberFormat("pt-BR").format(value)
}

export function formatClock(iso: string): string {
  const then = Date.parse(iso)
  if (Number.isNaN(then)) return "--:--:--"
  return new Intl.DateTimeFormat("pt-BR", {
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hour12: false,
  }).format(then)
}

export function formatRelative(iso: string, now = Date.now()): string {
  const then = Date.parse(iso)
  if (Number.isNaN(then)) return iso
  const delta = Math.round((now - then) / 1000)
  if (delta < 5) return "agora"
  if (delta < 60) return `há ${delta} s`
  const minutes = Math.floor(delta / 60)
  if (minutes < 60) return `há ${minutes} min`
  const hours = Math.floor(minutes / 60)
  if (hours < 24) return `há ${hours} h`
  return new Intl.DateTimeFormat("pt-BR", {
    day: "2-digit",
    month: "short",
    year: "numeric",
  }).format(then)
}

export function byNewest<T extends { timestamp: string }>(items: T[]): T[] {
  return [...items].sort(
    (a, b) => timestampValue(b.timestamp) - timestampValue(a.timestamp)
  )
}

function timestampValue(iso: string): number {
  const value = Date.parse(iso)
  return Number.isNaN(value) ? 0 : value
}
