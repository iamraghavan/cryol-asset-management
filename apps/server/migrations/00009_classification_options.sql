-- +goose Up
CREATE TABLE classification_category (
 code text PRIMARY KEY CHECK(code='' OR code ~ '^[a-z][a-z0-9._-]{0,23}$'),
 label text NOT NULL CHECK(char_length(label) BETWEEN 1 AND 64), sort_order integer NOT NULL DEFAULT 100,
 created_by uuid REFERENCES app_user, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE classification_option (
 category_code text NOT NULL REFERENCES classification_category,
 value text NOT NULL CHECK(char_length(value) BETWEEN 1 AND 48), label text NOT NULL CHECK(char_length(label) BETWEEN 1 AND 100),
 created_by uuid REFERENCES app_user, created_at timestamptz NOT NULL DEFAULT now(), PRIMARY KEY(category_code,value)
);
INSERT INTO classification_category(code,label,sort_order) VALUES
 ('type','Type',1),('department','Department',2),('location','Location',3),('environment','Environment',4),('priority','Priority',5),('','General labels',6);
INSERT INTO classification_option(category_code,value,label) VALUES
 ('type','laptop','Laptop'),('type','desktop','Desktop'),('type','workstation','Workstation'),('type','server','Server'),('type','tablet','Tablet'),('type','phone','Phone'),
 ('type','keyboard','Keyboard'),('type','mouse','Mouse'),('type','monitor','Monitor'),('type','printer','Printer'),('type','camera','Camera'),('type','external-storage','External storage'),
 ('department','it','IT'),('department','finance','Finance'),('department','hr','Human resources'),('department','operations','Operations'),('department','sales','Sales'),('department','support','Support'),
 ('location','head-office','Head office'),('location','remote','Remote'),('location','warehouse','Warehouse'),
 ('environment','production','Production'),('environment','staging','Staging'),('environment','development','Development'),
 ('priority','critical','Critical'),('priority','high','High'),('priority','normal','Normal'),('priority','low','Low'),('','critical','Critical'),('','required','Required');
UPDATE peripheral_event e SET class=p.class,transport=p.transport FROM peripheral_device p WHERE e.agent_id=p.agent_id AND e.device_key=p.device_key AND e.class='';
