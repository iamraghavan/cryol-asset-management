-- name: MaintenanceSummary :one
SELECT jsonb_build_object(
 'openWorkOrders',(SELECT count(*) FROM work_order WHERE status NOT IN ('completed','cancelled')),
 'overdueWorkOrders',(SELECT count(*) FROM work_order WHERE status NOT IN ('completed','cancelled') AND due_at<now()),
 'lowStock',(SELECT count(*) FROM spare_stock WHERE quantity<=reorder_level),
 'criticalLowStock',(SELECT count(*) FROM spare_stock s JOIN spare_part p ON p.id=s.part_id WHERE s.quantity<=s.reorder_level AND p.critical),
 'unreadNotifications',(SELECT count(*) FROM maintenance_notification WHERE read_at IS NULL),
 'pendingJobs',(SELECT count(*) FROM domain_outbox WHERE state IN ('pending','queued')),
 'failedJobs',(SELECT count(*) FROM domain_outbox WHERE state='failed'),
 'meanRepairHours',(SELECT coalesce(round(avg(extract(epoch FROM (completed_at-started_at))/3600)::numeric,2),0) FROM work_order WHERE status='completed' AND started_at IS NOT NULL),
 'costs',coalesce((SELECT jsonb_agg(jsonb_build_object('currency',currency,'amount',amount::text) ORDER BY currency) FROM
  (SELECT currency,sum(amount) amount FROM (
    SELECT currency,actual_cost amount FROM work_order WHERE status='completed'
    UNION ALL SELECT currency,(-delta)*unit_cost FROM stock_movement WHERE work_order_id IS NOT NULL AND delta<0
   ) costs GROUP BY currency) totals),'[]'::jsonb)
)::jsonb AS summary;
