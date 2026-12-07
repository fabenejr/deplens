import * as React from 'react'
import clsx from 'clsx'

export function Button(props: React.ButtonHTMLAttributes<HTMLButtonElement>) {
  return <button {...props} className={clsx('btn', props.className)} />
}
