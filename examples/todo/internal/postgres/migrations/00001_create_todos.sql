-- +goose Up
CREATE TABLE todos (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    owner_id   text        NOT NULL,
    title      text        NOT NULL,
    note       text,
    done       boolean     NOT NULL DEFAULT false,
    due_at     timestamptz,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX todos_owner_id_idx ON todos (owner_id, id DESC);

-- +goose Down
DROP TABLE todos;
