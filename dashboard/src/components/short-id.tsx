import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip.tsx"

export function ShortId({ id }: { id: string }) {
  if (id.length <= 8) {
    return <span className="font-mono text-xs">{id}</span>
  }

  return (
    <Tooltip>
      <TooltipTrigger
        render={<span />}
        className="cursor-default font-mono text-xs"
        aria-label={id}
      >
        {id.slice(0, 8)}
      </TooltipTrigger>
      <TooltipContent>{id}</TooltipContent>
    </Tooltip>
  )
}
