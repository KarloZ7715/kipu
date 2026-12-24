-- +goose Up

-- unaccent is a trusted extension in PostgreSQL 13+, so kipu_migrator can
-- install it without superuser privileges.
CREATE EXTENSION IF NOT EXISTS unaccent;

-- Immutable wrapper over unaccent (with NFC normalization for combining
-- marks) so accent-insensitive catalog search can be inlined and indexed.
-- +goose StatementBegin
CREATE FUNCTION public.f_unaccent(text) RETURNS text
LANGUAGE sql IMMUTABLE STRICT PARALLEL SAFE AS $$
    SELECT public.unaccent('public.unaccent'::regdictionary, normalize($1, NFC))
$$;
-- +goose StatementEnd

-- +goose Down

DROP FUNCTION IF EXISTS public.f_unaccent(text);
DROP EXTENSION IF EXISTS unaccent;
