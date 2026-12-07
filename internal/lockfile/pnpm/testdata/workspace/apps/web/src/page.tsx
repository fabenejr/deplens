import { useState } from 'react'
import type { ReactNode } from 'react'
import { z } from 'zod'
import { Button } from '@fixture/ui'
import { cn } from '@/lib/cn'
import { tokens } from '@shared/tokens'
import clsx from 'clsx'
import ts from 'typescript'
import leftPad from 'left-pad'
export { default as Link } from 'next/link'

export function Page({ children }: { children: ReactNode }) {
  const [n] = useState(z.number().parse(1))
  return <Button className={cn(clsx(tokens), leftPad(String(n), 2), ts.version)}>{children}</Button>
}
