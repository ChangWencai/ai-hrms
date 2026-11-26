-- Apply once after DATABASE_SCHEMA.sql V1.2 and migrations 0002.
ALTER TABLE employee_private_profiles
    ADD COLUMN gender_code_ciphertext VARBINARY(512) NULL AFTER phone_lookup_hash;
