import type { MaintenanceMode } from '../maintenance'
export const maintenanceModes: MaintenanceMode[] = ['work-orders', 'locations', 'qualifications', 'asset-details', 'parts', 'stock', 'movements', 'plans', 'notifications', 'jobs']
export const maintenanceLabels: Record<MaintenanceMode, string> = { 'work-orders': 'Work orders', locations: 'Locations', qualifications: 'Qualifications', 'asset-details': 'Asset hierarchy', parts: 'Spare parts', stock: 'Storeroom stock', movements: 'Stock movements', plans: 'Maintenance plans', notifications: 'Notifications', jobs: 'Background jobs' }
