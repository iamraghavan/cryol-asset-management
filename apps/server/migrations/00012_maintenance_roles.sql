-- +goose Up
INSERT INTO app_permission VALUES('conditions.write');
INSERT INTO role_permission VALUES('system-administrator','conditions.write');
INSERT INTO app_role VALUES('maintenance-manager'),('stock-controller'),('condition-integration');
INSERT INTO role_permission SELECT 'maintenance-manager',code FROM app_permission
 WHERE code IN ('maintenance.read','maintenance.manage','stock.manage','conditions.write','assets.read','people.read');
INSERT INTO role_permission SELECT 'stock-controller',code FROM app_permission
 WHERE code IN ('maintenance.read','stock.manage','assets.read','people.read');
INSERT INTO role_permission VALUES('condition-integration','conditions.write');
