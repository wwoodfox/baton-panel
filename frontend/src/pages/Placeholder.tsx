import type { ReactNode } from 'react'
import { Card, Page, PageHeader } from '@/components/ui/Card'
import { Wrench } from 'lucide-react'

// Phase 2 占位页：4G Modem / WiFi / 文件 / Docker
export default function Placeholder({
  title,
  subtitle,
  icon,
}: {
  title: string
  subtitle: string
  icon: ReactNode
}) {
  return (
    <>
      <PageHeader title={title} subtitle={subtitle} icon={icon} />
      <Page>
        <Card className="flex flex-col items-center justify-center py-16 text-center">
          <div className="w-12 h-12 rounded-xl bg-bg-hover flex items-center justify-center mb-4">
            <Wrench className="text-accent-cyan" size={22} />
          </div>
          <h3 className="text-base font-medium text-gray-200 mb-1">{title} · 开发中</h3>
          <p className="text-sm text-muted max-w-sm">
            此模块属于 Phase 2 范围，将在骨架版本验证通过后实现。
            当前可用：仪表盘、终端、系统设置。
          </p>
        </Card>
      </Page>
    </>
  )
}
