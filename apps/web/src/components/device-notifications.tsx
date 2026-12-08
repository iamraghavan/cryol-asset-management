import { useQueryClient } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { Link } from 'react-router'
import { Bell, X } from 'lucide-react'
import { createPortal } from 'react-dom'
import { useUIState } from '../lib/ui-state'

type DeviceUpdate = { ready?: boolean; agentId: string; hostname: string; name: string; kind: string; severity: string; isNew: boolean }

export function DeviceNotifications() {
  const organization = useUIState(state => state.organization)
  const client = useQueryClient()
  const [notification, setNotification] = useState<DeviceUpdate | null>(null)
  useEffect(() => {
    if (typeof EventSource === 'undefined') return
    const stream = new EventSource('/api/v1/peripheral-events/stream?view=user&organization=' + encodeURIComponent(organization))
    stream.onmessage = event => {
      let update: DeviceUpdate
      try { update = JSON.parse(event.data) as DeviceUpdate } catch { return }
      if (update.ready) return
      void client.invalidateQueries({ queryKey: ['peripherals'] })
      void client.invalidateQueries({ queryKey: ['agents'] })
      void client.invalidateQueries({ queryKey: ['classifications'] })
      if (update.kind !== 'discovered') setNotification(update)
    }
    return () => stream.close()
  }, [client, organization])
  if (!notification) return null
  const title = notification.kind === 'disconnected' ? 'Device disconnected' : notification.isNew ? 'New device connected' : 'Device reconnected'
  const content = <aside className={'device-notification ' + (notification.severity === 'critical' ? 'device-notification-critical' : '')} role="status" aria-live="polite">
    <Bell size={20} /><div><strong>{title}</strong><p>{notification.name} · {notification.hostname || 'Endpoint'}</p><Link to={'/console/agents?' + new URLSearchParams({ agent: notification.agentId, tab: 'devices', section: 'alerts' })} onClick={() => setNotification(null)}>Review endpoint alerts</Link></div>
    <button className="icon-button" aria-label="Dismiss device notification" onClick={() => setNotification(null)}><X size={16} /></button>
  </aside>
  const dialogs = document.querySelectorAll<HTMLElement>('[role="dialog"][data-state="open"]')
  return dialogs.length ? createPortal(content, dialogs[dialogs.length - 1]) : content
}
