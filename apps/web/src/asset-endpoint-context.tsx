import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import { Monitor, Usb } from 'lucide-react'
import { request } from './lib/api'

export function AssetEndpointContext({ assetId, peripherals }: { assetId: string; peripherals: boolean }) {
  const linked = useQuery({ queryKey: ['agents', 'asset-context', assetId], queryFn: () => request<{ items: { id: string; hostname: string; status: string; connectedCount: number; alertCount: number }[] }>('/assets/' + assetId + '/endpoints'), refetchInterval: 10000, retry: false })
  return <section className="asset-endpoint-context"><h3><Monitor size={16} />Endpoint monitoring</h3>{linked.isPending && <p role="status">Loading linked endpoints…</p>}{linked.isError && <p role="alert">{linked.error.message}</p>}{linked.data?.items.length === 0 && <p className="muted">No endpoint is linked. Link this asset from an endpoint's overview to share classifications and track its devices.</p>}{linked.data?.items.map(item => <div className="asset-endpoint-card" key={item.id}><div><strong>{item.hostname || 'Endpoint'}</strong><span className={item.status === 'online' ? 'badge' : 'badge badge-muted'}>{item.status}</span></div><Link className="text-button" to={'/console/agents?' + new URLSearchParams({ agent: item.id, tab: peripherals ? 'devices' : 'hardware', section: item.alertCount ? 'alerts' : 'devices' })}><Usb size={14} />{peripherals ? item.connectedCount + ' connected · ' + item.alertCount + ' alerts' : 'Open endpoint overview'}</Link></div>)}</section>
}
