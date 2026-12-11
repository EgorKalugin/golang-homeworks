-- +goose Up
ALTER TABLE budgets ADD COLUMN user_id BIGINT NOT NULL DEFAULT 0 CHECK (user_id >= 0);
ALTER TABLE budgets DROP CONSTRAINT budgets_category_key;
ALTER TABLE budgets ADD CONSTRAINT budgets_user_category_key UNIQUE (user_id, category);

ALTER TABLE expenses ADD COLUMN user_id BIGINT NOT NULL DEFAULT 0 CHECK (user_id >= 0);
DROP INDEX expenses_category_date_idx;
CREATE INDEX expenses_user_category_date_idx ON expenses (user_id, category, date);
CREATE INDEX expenses_user_date_idx ON expenses (user_id, date DESC, id DESC);

CREATE TABLE ledger_report_versions (
    user_id BIGINT PRIMARY KEY,
    version UUID NOT NULL DEFAULT gen_random_uuid()
);

INSERT INTO ledger_report_versions (user_id) VALUES (0);

-- +goose StatementBegin
CREATE FUNCTION bump_ledger_report_version() RETURNS TRIGGER LANGUAGE plpgsql AS $$
BEGIN
    IF TG_OP = 'DELETE' OR (TG_OP = 'UPDATE' AND OLD.user_id <> NEW.user_id) THEN
        INSERT INTO ledger_report_versions (user_id) VALUES (OLD.user_id)
        ON CONFLICT (user_id) DO UPDATE SET version = EXCLUDED.version;
    END IF;
    IF TG_OP <> 'DELETE' THEN
        INSERT INTO ledger_report_versions (user_id) VALUES (NEW.user_id)
        ON CONFLICT (user_id) DO UPDATE SET version = EXCLUDED.version;
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER budgets_report_version AFTER INSERT OR UPDATE OR DELETE ON budgets
    FOR EACH ROW EXECUTE FUNCTION bump_ledger_report_version();
CREATE TRIGGER expenses_report_version AFTER INSERT OR UPDATE OR DELETE ON expenses
    FOR EACH ROW EXECUTE FUNCTION bump_ledger_report_version();

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM budgets WHERE user_id > 0)
        OR EXISTS (SELECT 1 FROM expenses WHERE user_id > 0) THEN
        RAISE EXCEPTION 'cannot remove ownership while user data exists';
    END IF;
END;
$$;
-- +goose StatementEnd

DROP TRIGGER expenses_report_version ON expenses;
DROP TRIGGER budgets_report_version ON budgets;
DROP FUNCTION bump_ledger_report_version();
DROP TABLE ledger_report_versions;

DROP INDEX expenses_user_date_idx;
DROP INDEX expenses_user_category_date_idx;
ALTER TABLE expenses DROP COLUMN user_id;
CREATE INDEX expenses_category_date_idx ON expenses (category, date);

ALTER TABLE budgets ADD CONSTRAINT budgets_category_key UNIQUE (category);
ALTER TABLE budgets DROP CONSTRAINT budgets_user_category_key;
ALTER TABLE budgets DROP COLUMN user_id;
