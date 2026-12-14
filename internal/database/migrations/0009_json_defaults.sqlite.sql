-- 0009 (SQLite): sem equivalente barato de SET DEFAULT (exigiria
-- reconstruir cada tabela). A garantia no SQLite é o hook BeforeSave
-- nos models + triggers json_valid da 0007. Statement neutro só para
-- registrar a versão nos dois dialetos.
SELECT 1;
