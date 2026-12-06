-- Lets the application remove the HNSW index of a deleted embedding space.
-- The index belongs to the owner (docmind_ensure_space_index is SECURITY DEFINER), so the
-- application role cannot drop it directly. Only spaces that no longer exist lose their index.

CREATE FUNCTION docmind_drop_space_index(p_space uuid)
RETURNS void
LANGUAGE plpgsql VOLATILE SECURITY DEFINER SET search_path = public, pg_temp AS $$
BEGIN
  IF EXISTS (SELECT 1 FROM embedding_spaces WHERE id = p_space) THEN
    RAISE EXCEPTION 'embedding space % still exists', p_space;
  END IF;
  EXECUTE format('DROP INDEX IF EXISTS %I', 'chunk_emb_' || replace(p_space::text, '-', '') || '_hnsw');
END $$;

REVOKE ALL ON FUNCTION docmind_drop_space_index(uuid) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION docmind_drop_space_index(uuid) TO docmind_app_group;
