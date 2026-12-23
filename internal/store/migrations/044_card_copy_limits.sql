-- Lorcast may set a card-specific deck copy limit. NULL means the normal limit
-- of four, while zero means that the card may be included any number of times.
ALTER TABLE cards ADD COLUMN max_copies INTEGER CHECK (max_copies IS NULL OR max_copies >= 0);
