import { cn } from '@/lib/utils'
import type { ReactNode } from 'react'

export function Card({ className, children }: { className?: string; children: ReactNode }) {
  return <div className={cn('card p-5', className)}>{children}</div>
}

export function PageHeader({
  title,
  subtitle,
  icon,
  actions,
}: {
  title: string
  subtitle?: string
  icon?: ReactNode
  actions?: ReactNode
}) {
  return (
    <div className="flex items-center justify-between px-6 py-4 border-b border-bg-border sticky top-0 bg-bg-base/80 backdrop-blur z-10">
      <div className="flex items-center gap-3">
        {icon && <div className="text-accent-cyan">{icon}</div>}
        <div>
          <h1 className="text-base font-semibold text-gray-100">{title}</h1>
          {subtitle && <p className="text-xs text-muted mt-0.5">{subtitle}</p>}
        </div>
      </div>
      {actions && <div className="flex items-center gap-2">{actions}</div>}
    </div>
  )
}

export function Page({ className, children }: { className?: string; children: ReactNode }) {
  return <div className={cn('p-6', className || 'space-y-6')}>{children}</div>
}
