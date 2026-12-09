-- Deleting a catalog, a store or an account cascades down to categorie,
-- but item.categorie_id had no ON DELETE action, so any of those deletes
-- failed as soon as the category held an item.
ALTER TABLE item
    DROP CONSTRAINT IF EXISTS item_categorie_id_fkey,
    ADD CONSTRAINT item_categorie_id_fkey
        FOREIGN KEY (categorie_id) REFERENCES categorie(categorie_id) ON DELETE CASCADE;
