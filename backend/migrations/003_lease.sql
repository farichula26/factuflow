-- Lease del envío en curso: impide que dos handlers envíen el mismo CPE a la vez.
ALTER TABLE comprobantes ADD COLUMN lease_until timestamptz;
