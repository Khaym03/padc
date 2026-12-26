import { RadioGroup as Primitive } from "radix-ui"
import type { ComponentProps, ReactNode } from "react"

import { cn } from "@/lib/utils"

export function RadioGroup({ className, ...props }: ComponentProps<typeof Primitive.Root>) {
  return <Primitive.Root className={cn("grid gap-2", className)} {...props} />
}

/** A choice drawn as a card: the whole card is the control. */
export function RadioCard({ className, children, ...props }: ComponentProps<typeof Primitive.Item> & { children: ReactNode }) {
  return (
    <Primitive.Item
      className={cn(
        "hover:bg-accent/60 data-[state=checked]:border-foreground data-[state=checked]:bg-accent/60 rounded-md border px-3 py-2.5 text-left transition-colors",
        className,
      )}
      {...props}
    >
      {children}
    </Primitive.Item>
  )
}
