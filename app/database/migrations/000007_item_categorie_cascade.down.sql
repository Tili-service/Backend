ALTER TABLE item
    DROP CONSTRAINT IF EXISTS item_categorie_id_fkey,
    ADD CONSTRAINT item_categorie_id_fkey
        FOREIGN KEY (categorie_id) REFERENCES categorie(categorie_id);
