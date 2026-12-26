import { Switch as Primitive } from "radix-ui"
import type { ComponentProps } from "react"

import { cn } from "@/lib/utils"

export function Switch({ className, ...props }: ComponentProps<typeof Primitive.Root>) {
  return (
    <Primitive.Root
      className={cn("bg-input data-[state=checked]:bg-primary inline-flex h-4 w-7 shrink-0 items-center rounded-full transition-colors", className)}
      {...props}
    >
      <Primitive.Thumb className="bg-background block size-3 translate-x-0.5 rounded-full transition-transform data-[state=checked]:translate-x-3.5" />
    </Primitive.Root>
  )
}
