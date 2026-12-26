import { cn } from "@/lib/utils"

export function CodeBlock({ code, className }: { code: string; className?: string }) {
  return (
    <pre tabIndex={0} className={cn("selectable bg-muted overflow-auto rounded-md p-3 font-mono text-xs leading-5", className)}>
      <code>{code}</code>
    </pre>
  )
}
