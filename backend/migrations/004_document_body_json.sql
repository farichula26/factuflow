-- json (no jsonb): conserva el texto tal cual. El documentBody se envía a APISUNAT y el orden de claves es la
-- secuencia UBL; jsonb lo reordenaba y SUNAT respondía 0306. Las filas previas ya quedaron reordenadas: un CPE
-- en ERROR/EXCEPCION se corrige editándolo (PUT reconstruye el body).
ALTER TABLE comprobantes ALTER COLUMN document_body TYPE json USING document_body::json;
ALTER TABLE intentos ALTER COLUMN body_previo TYPE json USING body_previo::json;
