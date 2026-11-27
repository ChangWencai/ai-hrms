-- AI Native HR SaaS
-- Schema baseline: V1.2
-- MySQL 8.0.16+, InnoDB, utf8mb4
-- IDs are assigned by the application. Tenant-owned tables use (tenant_id, id) primary keys.
-- Status values are VARCHAR and are constrained by domain services.
SET NAMES utf8mb4;

-- =========================================================
-- 1. SaaS and identity
-- =========================================================

CREATE TABLE saas_plans (
    id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(64) NOT NULL,
    name VARCHAR(128) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    limits_json JSON NULL,
    features_json JSON NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_saas_plans_code (code)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE tenants (
    id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(64) NOT NULL,
    name VARCHAR(255) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    timezone VARCHAR(64) NOT NULL DEFAULT 'Asia/Shanghai',
    locale VARCHAR(16) NOT NULL DEFAULT 'zh-CN',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_tenants_code (code),
    KEY idx_tenants_status_created (status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE tenant_settings (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    setting_key VARCHAR(96) NOT NULL,
    setting_value_json JSON NULL,
    updated_by_membership_id BIGINT UNSIGNED NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_tenant_settings_key (tenant_id, setting_key),
    KEY idx_tenant_settings_updated (tenant_id, updated_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE tenant_subscriptions (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    plan_id BIGINT UNSIGNED NOT NULL,
    status VARCHAR(24) NOT NULL,
    starts_at DATETIME(3) NOT NULL,
    ends_at DATETIME(3) NULL,
    billing_period VARCHAR(24) NOT NULL,
    external_subscription_ref VARCHAR(128) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_tenant_subscriptions_status (tenant_id, status, ends_at),
    CONSTRAINT fk_tenant_subscriptions_plan FOREIGN KEY (plan_id) REFERENCES saas_plans (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE webhook_subscriptions (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    name VARCHAR(128) NOT NULL,
    target_url VARCHAR(512) NOT NULL,
    secret_ciphertext VARBINARY(512) NULL,
    event_types_json JSON NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    last_event_at DATETIME(3) NULL,
    last_status VARCHAR(24) NULL,
    last_error VARCHAR(512) NULL,
    last_delivered_at DATETIME(3) NULL,
    version BIGINT UNSIGNED NOT NULL DEFAULT 1,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_webhook_subscriptions_status (tenant_id, status),
    CONSTRAINT fk_webhook_subscriptions_tenant FOREIGN KEY (tenant_id) REFERENCES tenants (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE saas_invoices (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    invoice_no VARCHAR(64) NOT NULL,
    period_start DATE NOT NULL,
    period_end DATE NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'issued',
    plan_code VARCHAR(64) NULL,
    plan_amount_cents BIGINT UNSIGNED NOT NULL DEFAULT 0,
    ai_runs BIGINT UNSIGNED NOT NULL DEFAULT 0,
    ai_tokens BIGINT UNSIGNED NOT NULL DEFAULT 0,
    ai_amount_cents BIGINT UNSIGNED NOT NULL DEFAULT 0,
    total_amount_cents BIGINT UNSIGNED NOT NULL DEFAULT 0,
    currency VARCHAR(8) NOT NULL DEFAULT 'CNY',
    issued_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    paid_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_saas_invoices_no (tenant_id, invoice_no),
    UNIQUE KEY uq_saas_invoices_period (tenant_id, period_start),
    KEY idx_saas_invoices_status (tenant_id, status, period_start),
    CONSTRAINT fk_saas_invoices_tenant FOREIGN KEY (tenant_id) REFERENCES tenants (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE tenant_usage_monthly (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    period_start DATE NOT NULL,
    active_employees INT UNSIGNED NOT NULL DEFAULT 0,
    ai_input_tokens BIGINT UNSIGNED NOT NULL DEFAULT 0,
    ai_output_tokens BIGINT UNSIGNED NOT NULL DEFAULT 0,
    ai_runs BIGINT UNSIGNED NOT NULL DEFAULT 0,
    parsed_documents BIGINT UNSIGNED NOT NULL DEFAULT 0,
    file_bytes BIGINT UNSIGNED NOT NULL DEFAULT 0,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_tenant_usage_period (tenant_id, period_start)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE users (
    id BIGINT UNSIGNED NOT NULL,
    display_name VARCHAR(128) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    last_login_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    KEY idx_users_status (status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE auth_identities (
    id BIGINT UNSIGNED NOT NULL,
    user_id BIGINT UNSIGNED NOT NULL,
    provider_code VARCHAR(48) NOT NULL,
    provider_subject_hash BINARY(32) NOT NULL,
    subject_hint_ciphertext VARBINARY(512) NULL,
    secret_hash VARCHAR(255) NULL,
    verified_at DATETIME(3) NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_auth_provider_subject (provider_code, provider_subject_hash),
    KEY idx_auth_user_provider (user_id, provider_code),
    CONSTRAINT fk_auth_identities_user FOREIGN KEY (user_id) REFERENCES users (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE tenant_memberships (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    user_id BIGINT UNSIGNED NOT NULL,
    employee_id BIGINT UNSIGNED NULL,
    member_code VARCHAR(64) NULL,
    display_name VARCHAR(128) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'invited',
    joined_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_membership_user (tenant_id, user_id),
    UNIQUE KEY uq_membership_code (tenant_id, member_code),
    KEY idx_membership_status (tenant_id, status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE tenant_invitations (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    email_lookup_hash BINARY(32) NOT NULL,
    email_display_ciphertext VARBINARY(512) NOT NULL,
    role_id BIGINT UNSIGNED NULL,
    invited_by_membership_id BIGINT UNSIGNED NOT NULL,
    token_hash BINARY(32) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'pending',
    expires_at DATETIME(3) NOT NULL,
    accepted_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_tenant_invitation_token (tenant_id, token_hash),
    KEY idx_tenant_invitation_email (tenant_id, email_lookup_hash, status),
    KEY idx_tenant_invitation_expiry (tenant_id, status, expires_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE roles (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(64) NOT NULL,
    name VARCHAR(128) NOT NULL,
    is_system BOOLEAN NOT NULL DEFAULT FALSE,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_roles_code (tenant_id, code),
    KEY idx_roles_status (tenant_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE permissions (
    id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(128) NOT NULL,
    resource_code VARCHAR(96) NOT NULL,
    action_code VARCHAR(48) NOT NULL,
    description VARCHAR(255) NULL,
    PRIMARY KEY (id),
    UNIQUE KEY uq_permissions_code (code),
    KEY idx_permissions_resource (resource_code, action_code)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE role_permissions (
    tenant_id BIGINT UNSIGNED NOT NULL,
    role_id BIGINT UNSIGNED NOT NULL,
    permission_id BIGINT UNSIGNED NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, role_id, permission_id),
    KEY idx_role_permissions_permission (permission_id),
    CONSTRAINT fk_role_permissions_role FOREIGN KEY (tenant_id, role_id) REFERENCES roles (tenant_id, id),
    CONSTRAINT fk_role_permissions_permission FOREIGN KEY (permission_id) REFERENCES permissions (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE platform_roles (
    id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(64) NOT NULL,
    name VARCHAR(128) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_platform_roles_code (code)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE platform_role_permissions (
    role_id BIGINT UNSIGNED NOT NULL,
    permission_id BIGINT UNSIGNED NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (role_id, permission_id),
    CONSTRAINT fk_platform_role_permissions_role FOREIGN KEY (role_id) REFERENCES platform_roles (id),
    CONSTRAINT fk_platform_role_permissions_permission FOREIGN KEY (permission_id) REFERENCES permissions (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE platform_user_roles (
    user_id BIGINT UNSIGNED NOT NULL,
    role_id BIGINT UNSIGNED NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (user_id, role_id),
    CONSTRAINT fk_platform_user_roles_user FOREIGN KEY (user_id) REFERENCES users (id),
    CONSTRAINT fk_platform_user_roles_role FOREIGN KEY (role_id) REFERENCES platform_roles (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE membership_roles (
    tenant_id BIGINT UNSIGNED NOT NULL,
    membership_id BIGINT UNSIGNED NOT NULL,
    role_id BIGINT UNSIGNED NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, membership_id, role_id),
    KEY idx_membership_roles_role (tenant_id, role_id),
    CONSTRAINT fk_membership_roles_membership FOREIGN KEY (tenant_id, membership_id) REFERENCES tenant_memberships (tenant_id, id),
    CONSTRAINT fk_membership_roles_role FOREIGN KEY (tenant_id, role_id) REFERENCES roles (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE data_scope_rules (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    role_id BIGINT UNSIGNED NOT NULL,
    resource_code VARCHAR(96) NOT NULL,
    scope_type VARCHAR(32) NOT NULL,
    scope_config_json JSON NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_data_scope_role_resource (tenant_id, role_id, resource_code),
    CONSTRAINT fk_data_scope_role FOREIGN KEY (tenant_id, role_id) REFERENCES roles (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- =========================================================
-- 2. Organization and employee lifecycle
-- =========================================================

CREATE TABLE legal_entities (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(64) NOT NULL,
    name VARCHAR(255) NOT NULL,
    registration_no_ciphertext VARBINARY(512) NULL,
    registration_no_lookup_hash BINARY(32) NULL,
    country_code CHAR(2) NOT NULL DEFAULT 'CN',
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_legal_entities_code (tenant_id, code),
    KEY idx_legal_entities_status (tenant_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE departments (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    parent_id BIGINT UNSIGNED NULL,
    code VARCHAR(64) NOT NULL,
    name VARCHAR(128) NOT NULL,
    sort_order INT NOT NULL DEFAULT 0,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    valid_from DATE NOT NULL,
    valid_to DATE NULL,
    version BIGINT UNSIGNED NOT NULL DEFAULT 1,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_departments_code (tenant_id, code),
    KEY idx_departments_parent (tenant_id, parent_id, sort_order),
    KEY idx_departments_status (tenant_id, status),
    CONSTRAINT fk_departments_parent FOREIGN KEY (tenant_id, parent_id) REFERENCES departments (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE job_levels (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(64) NOT NULL,
    name VARCHAR(128) NOT NULL,
    rank_order INT NOT NULL DEFAULT 0,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_job_levels_code (tenant_id, code),
    KEY idx_job_levels_rank (tenant_id, rank_order)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE positions (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    department_id BIGINT UNSIGNED NULL,
    default_job_level_id BIGINT UNSIGNED NULL,
    code VARCHAR(64) NOT NULL,
    title VARCHAR(128) NOT NULL,
    description TEXT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    version BIGINT UNSIGNED NOT NULL DEFAULT 1,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_positions_code (tenant_id, code),
    KEY idx_positions_department (tenant_id, department_id, status),
    CONSTRAINT fk_positions_department FOREIGN KEY (tenant_id, department_id) REFERENCES departments (tenant_id, id),
    CONSTRAINT fk_positions_job_level FOREIGN KEY (tenant_id, default_job_level_id) REFERENCES job_levels (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE employees (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    display_name VARCHAR(128) NOT NULL,
    preferred_name VARCHAR(128) NULL,
    work_email_ciphertext VARBINARY(512) NULL,
    work_email_lookup_hash BINARY(32) NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    source_code VARCHAR(32) NOT NULL DEFAULT 'manual',
    archived_at DATETIME(3) NULL,
    version BIGINT UNSIGNED NOT NULL DEFAULT 1,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_employees_name (tenant_id, display_name),
    KEY idx_employees_status (tenant_id, status, created_at),
    KEY idx_employees_work_email_hash (tenant_id, work_email_lookup_hash)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE employee_private_profiles (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    employee_id BIGINT UNSIGNED NOT NULL,
    phone_ciphertext VARBINARY(512) NULL,
    phone_lookup_hash BINARY(32) NULL,
    personal_email_ciphertext VARBINARY(512) NULL,
    personal_email_lookup_hash BINARY(32) NULL,
    national_id_ciphertext VARBINARY(1024) NULL,
    national_id_lookup_hash BINARY(32) NULL,
    address_ciphertext VARBINARY(2048) NULL,
    emergency_contact_ciphertext VARBINARY(2048) NULL,
    encryption_key_version VARCHAR(64) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_employee_private_profile (tenant_id, employee_id),
    UNIQUE KEY uq_employee_national_id_hash (tenant_id, national_id_lookup_hash),
    KEY idx_employee_phone_hash (tenant_id, phone_lookup_hash),
    CONSTRAINT fk_employee_private_employee FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE employments (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    employee_id BIGINT UNSIGNED NOT NULL,
    legal_entity_id BIGINT UNSIGNED NOT NULL,
    rehire_of_employment_id BIGINT UNSIGNED NULL,
    employment_no VARCHAR(64) NOT NULL,
    employment_type VARCHAR(32) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'pending',
    hired_on DATE NOT NULL,
    probation_ends_on DATE NULL,
    terminated_on DATE NULL,
    termination_reason_code VARCHAR(48) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_employments_number (tenant_id, employment_no),
    KEY idx_employments_employee (tenant_id, employee_id, status),
    KEY idx_employments_entity_status (tenant_id, legal_entity_id, status),
    CONSTRAINT fk_employments_employee FOREIGN KEY (tenant_id, employee_id) REFERENCES employees (tenant_id, id),
    CONSTRAINT fk_employments_legal_entity FOREIGN KEY (tenant_id, legal_entity_id) REFERENCES legal_entities (tenant_id, id),
    CONSTRAINT fk_employments_rehire FOREIGN KEY (tenant_id, rehire_of_employment_id) REFERENCES employments (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE job_assignments (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    department_id BIGINT UNSIGNED NOT NULL,
    position_id BIGINT UNSIGNED NOT NULL,
    job_level_id BIGINT UNSIGNED NULL,
    manager_assignment_id BIGINT UNSIGNED NULL,
    assignment_type VARCHAR(24) NOT NULL DEFAULT 'primary',
    is_primary BOOLEAN NOT NULL DEFAULT TRUE,
    valid_from DATE NOT NULL,
    valid_to DATE NULL,
    change_reason_code VARCHAR(48) NULL,
    version BIGINT UNSIGNED NOT NULL DEFAULT 1,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_job_assignments_employment_period (tenant_id, employment_id, valid_from, valid_to),
    KEY idx_job_assignments_department_period (tenant_id, department_id, valid_from, valid_to),
    KEY idx_job_assignments_manager (tenant_id, manager_assignment_id),
    CONSTRAINT fk_job_assignments_employment FOREIGN KEY (tenant_id, employment_id) REFERENCES employments (tenant_id, id),
    CONSTRAINT fk_job_assignments_department FOREIGN KEY (tenant_id, department_id) REFERENCES departments (tenant_id, id),
    CONSTRAINT fk_job_assignments_position FOREIGN KEY (tenant_id, position_id) REFERENCES positions (tenant_id, id),
    CONSTRAINT fk_job_assignments_level FOREIGN KEY (tenant_id, job_level_id) REFERENCES job_levels (tenant_id, id),
    CONSTRAINT fk_job_assignments_manager FOREIGN KEY (tenant_id, manager_assignment_id) REFERENCES job_assignments (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE employment_events (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    event_type VARCHAR(48) NOT NULL,
    effective_on DATE NOT NULL,
    payload_json JSON NULL,
    actor_membership_id BIGINT UNSIGNED NULL,
    workflow_instance_id BIGINT UNSIGNED NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_employment_events_history (tenant_id, employment_id, effective_on, created_at),
    CONSTRAINT fk_employment_events_employment FOREIGN KEY (tenant_id, employment_id) REFERENCES employments (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE file_objects (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    storage_provider VARCHAR(32) NOT NULL,
    object_key VARCHAR(512) NOT NULL,
    original_name_ciphertext VARBINARY(1024) NULL,
    mime_type VARCHAR(128) NOT NULL,
    byte_size BIGINT UNSIGNED NOT NULL,
    content_sha256 BINARY(32) NOT NULL,
    encryption_key_version VARCHAR(64) NULL,
    classification VARCHAR(32) NOT NULL DEFAULT 'internal',
    created_by_membership_id BIGINT UNSIGNED NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_file_objects_storage_key (tenant_id, storage_provider, object_key),
    KEY idx_file_objects_hash (tenant_id, content_sha256),
    KEY idx_file_objects_created (tenant_id, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE employment_documents (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    file_object_id BIGINT UNSIGNED NOT NULL,
    document_type VARCHAR(48) NOT NULL,
    document_no_ciphertext VARBINARY(512) NULL,
    signed_on DATE NULL,
    valid_from DATE NULL,
    valid_to DATE NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_employment_documents_expiry (tenant_id, valid_to, status),
    CONSTRAINT fk_employment_documents_employment FOREIGN KEY (tenant_id, employment_id) REFERENCES employments (tenant_id, id),
    CONSTRAINT fk_employment_documents_file FOREIGN KEY (tenant_id, file_object_id) REFERENCES file_objects (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE onboarding_cases (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    target_start_on DATE NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    checklist_snapshot_json JSON NULL,
    workflow_instance_id BIGINT UNSIGNED NULL,
    completed_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_onboarding_case_employment (tenant_id, employment_id),
    KEY idx_onboarding_cases_status_start (tenant_id, status, target_start_on)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE onboarding_tasks (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    onboarding_case_id BIGINT UNSIGNED NOT NULL,
    task_code VARCHAR(64) NOT NULL,
    title VARCHAR(160) NOT NULL,
    assignee_membership_id BIGINT UNSIGNED NULL,
    due_at DATETIME(3) NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'pending',
    completed_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_onboarding_task_code (tenant_id, onboarding_case_id, task_code),
    KEY idx_onboarding_tasks_assignee (tenant_id, assignee_membership_id, status, due_at),
    CONSTRAINT fk_onboarding_tasks_case FOREIGN KEY (tenant_id, onboarding_case_id) REFERENCES onboarding_cases (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE probation_reviews (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    reviewer_membership_id BIGINT UNSIGNED NOT NULL,
    due_on DATE NOT NULL,
    decision_code VARCHAR(32) NULL,
    evaluation_ciphertext MEDIUMBLOB NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'pending',
    workflow_instance_id BIGINT UNSIGNED NULL,
    submitted_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_probation_reviews_due (tenant_id, status, due_on),
    KEY idx_probation_reviews_employment (tenant_id, employment_id, due_on)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE offboarding_cases (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    requested_last_day DATE NULL,
    confirmed_last_day DATE NULL,
    reason_code VARCHAR(48) NULL,
    reason_ciphertext VARBINARY(2048) NULL,
    checklist_snapshot_json JSON NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    workflow_instance_id BIGINT UNSIGNED NULL,
    completed_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_offboarding_cases_employment (tenant_id, employment_id, created_at),
    KEY idx_offboarding_cases_status_day (tenant_id, status, confirmed_last_day)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- =========================================================
-- 3. Recruitment
-- =========================================================

CREATE TABLE job_requisitions (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    requisition_no VARCHAR(64) NOT NULL,
    department_id BIGINT UNSIGNED NOT NULL,
    position_id BIGINT UNSIGNED NULL,
    requested_by_membership_id BIGINT UNSIGNED NOT NULL,
    hiring_manager_membership_id BIGINT UNSIGNED NULL,
    headcount SMALLINT UNSIGNED NOT NULL DEFAULT 1,
    target_start_on DATE NULL,
    salary_min_ciphertext VARBINARY(512) NULL,
    salary_max_ciphertext VARBINARY(512) NULL,
    currency_code CHAR(3) NOT NULL DEFAULT 'CNY',
    requirements_json JSON NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    workflow_instance_id BIGINT UNSIGNED NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_job_requisitions_no (tenant_id, requisition_no),
    KEY idx_job_requisitions_department_status (tenant_id, department_id, status),
    KEY idx_job_requisitions_status_created (tenant_id, status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE job_openings (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    requisition_id BIGINT UNSIGNED NOT NULL,
    opening_no VARCHAR(64) NOT NULL,
    title VARCHAR(160) NOT NULL,
    description TEXT NULL,
    location_code VARCHAR(64) NULL,
    channel_codes_json JSON NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    published_at DATETIME(3) NULL,
    closed_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_job_openings_no (tenant_id, opening_no),
    KEY idx_job_openings_status_published (tenant_id, status, published_at),
    CONSTRAINT fk_job_openings_requisition FOREIGN KEY (tenant_id, requisition_id) REFERENCES job_requisitions (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE candidates (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    candidate_no VARCHAR(64) NOT NULL,
    source_code VARCHAR(48) NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    converted_employee_id BIGINT UNSIGNED NULL,
    converted_employment_id BIGINT UNSIGNED NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_candidates_no (tenant_id, candidate_no),
    KEY idx_candidates_status_created (tenant_id, status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE candidate_private_profiles (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    candidate_id BIGINT UNSIGNED NOT NULL,
    full_name_ciphertext VARBINARY(512) NOT NULL,
    phone_ciphertext VARBINARY(512) NULL,
    phone_lookup_hash BINARY(32) NULL,
    email_ciphertext VARBINARY(512) NULL,
    email_lookup_hash BINARY(32) NULL,
    current_company_ciphertext VARBINARY(512) NULL,
    current_title_ciphertext VARBINARY(512) NULL,
    encryption_key_version VARCHAR(64) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_candidate_private_profile (tenant_id, candidate_id),
    KEY idx_candidate_phone_hash (tenant_id, phone_lookup_hash),
    CONSTRAINT fk_candidate_private_candidate FOREIGN KEY (tenant_id, candidate_id) REFERENCES candidates (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE candidate_documents (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    candidate_id BIGINT UNSIGNED NOT NULL,
    file_object_id BIGINT UNSIGNED NOT NULL,
    document_type VARCHAR(32) NOT NULL DEFAULT 'resume',
    source_page_count SMALLINT UNSIGNED NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'uploaded',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_candidate_documents_candidate (tenant_id, candidate_id, created_at),
    CONSTRAINT fk_candidate_documents_candidate FOREIGN KEY (tenant_id, candidate_id) REFERENCES candidates (tenant_id, id),
    CONSTRAINT fk_candidate_documents_file FOREIGN KEY (tenant_id, file_object_id) REFERENCES file_objects (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE applications (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    application_no VARCHAR(64) NOT NULL,
    candidate_id BIGINT UNSIGNED NOT NULL,
    job_opening_id BIGINT UNSIGNED NOT NULL,
    stage_code VARCHAR(48) NOT NULL DEFAULT 'applied',
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    applied_at DATETIME(3) NOT NULL,
    disposition_reason_code VARCHAR(48) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_applications_no (tenant_id, application_no),
    KEY idx_applications_candidate (tenant_id, candidate_id, created_at),
    KEY idx_applications_opening_stage (tenant_id, job_opening_id, stage_code, status),
    CONSTRAINT fk_applications_candidate FOREIGN KEY (tenant_id, candidate_id) REFERENCES candidates (tenant_id, id),
    CONSTRAINT fk_applications_opening FOREIGN KEY (tenant_id, job_opening_id) REFERENCES job_openings (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE interviews (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    application_id BIGINT UNSIGNED NOT NULL,
    interview_round SMALLINT UNSIGNED NOT NULL,
    interview_type VARCHAR(32) NOT NULL,
    scheduled_start DATETIME(3) NOT NULL,
    scheduled_end DATETIME(3) NOT NULL,
    timezone VARCHAR(64) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'scheduled',
    meeting_ref_ciphertext VARBINARY(1024) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_interviews_application (tenant_id, application_id, interview_round),
    KEY idx_interviews_schedule (tenant_id, scheduled_start, status),
    CONSTRAINT fk_interviews_application FOREIGN KEY (tenant_id, application_id) REFERENCES applications (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE interview_feedback (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    interview_id BIGINT UNSIGNED NOT NULL,
    interviewer_membership_id BIGINT UNSIGNED NOT NULL,
    recommendation_code VARCHAR(32) NULL,
    feedback_ciphertext MEDIUMBLOB NULL,
    evidence_ciphertext MEDIUMBLOB NULL,
    submitted_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_interview_feedback_reviewer (tenant_id, interview_id, interviewer_membership_id),
    CONSTRAINT fk_interview_feedback_interview FOREIGN KEY (tenant_id, interview_id) REFERENCES interviews (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE offers (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    application_id BIGINT UNSIGNED NOT NULL,
    offer_no VARCHAR(64) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    compensation_ciphertext MEDIUMBLOB NULL,
    currency_code CHAR(3) NOT NULL DEFAULT 'CNY',
    issued_at DATETIME(3) NULL,
    expires_at DATETIME(3) NULL,
    responded_at DATETIME(3) NULL,
    file_object_id BIGINT UNSIGNED NULL,
    workflow_instance_id BIGINT UNSIGNED NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_offers_no (tenant_id, offer_no),
    KEY idx_offers_application_status (tenant_id, application_id, status),
    CONSTRAINT fk_offers_application FOREIGN KEY (tenant_id, application_id) REFERENCES applications (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE resume_parse_results (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    candidate_document_id BIGINT UNSIGNED NOT NULL,
    parser_version VARCHAR(64) NOT NULL,
    model_code VARCHAR(96) NULL,
    status VARCHAR(24) NOT NULL,
    parsed_data_ciphertext MEDIUMBLOB NULL,
    evidence_ciphertext MEDIUMBLOB NULL,
    confidence DECIMAL(5,4) NULL,
    reviewed_by_membership_id BIGINT UNSIGNED NULL,
    reviewed_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_resume_parse_document (tenant_id, candidate_document_id, created_at),
    CONSTRAINT fk_resume_parse_document FOREIGN KEY (tenant_id, candidate_document_id) REFERENCES candidate_documents (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- =========================================================
-- 4. Attendance and leave
-- =========================================================

CREATE TABLE attendance_policies (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(64) NOT NULL,
    name VARCHAR(128) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_attendance_policies_code (tenant_id, code)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE attendance_policy_versions (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    policy_id BIGINT UNSIGNED NOT NULL,
    version_no INT UNSIGNED NOT NULL,
    rules_json JSON NOT NULL,
    effective_from DATE NOT NULL,
    effective_to DATE NULL,
    published_at DATETIME(3) NULL,
    created_by_membership_id BIGINT UNSIGNED NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_attendance_policy_version (tenant_id, policy_id, version_no),
    KEY idx_attendance_policy_effective (tenant_id, policy_id, effective_from, effective_to),
    CONSTRAINT fk_attendance_policy_version_policy FOREIGN KEY (tenant_id, policy_id) REFERENCES attendance_policies (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE shifts (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(64) NOT NULL,
    name VARCHAR(128) NOT NULL,
    start_local_time TIME NOT NULL,
    end_local_time TIME NOT NULL,
    crosses_midnight BOOLEAN NOT NULL DEFAULT FALSE,
    break_minutes SMALLINT UNSIGNED NOT NULL DEFAULT 0,
    timezone VARCHAR(64) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_shifts_code (tenant_id, code),
    KEY idx_shifts_status (tenant_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE shift_schedules (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    shift_id BIGINT UNSIGNED NOT NULL,
    work_date DATE NOT NULL,
    schedule_slot VARCHAR(24) NOT NULL DEFAULT 'primary',
    status VARCHAR(24) NOT NULL DEFAULT 'scheduled',
    assigned_by_membership_id BIGINT UNSIGNED NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_shift_schedule_slot (tenant_id, employment_id, work_date, schedule_slot),
    KEY idx_shift_schedules_date (tenant_id, work_date, shift_id),
    CONSTRAINT fk_shift_schedules_shift FOREIGN KEY (tenant_id, shift_id) REFERENCES shifts (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE attendance_punches (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    source_code VARCHAR(32) NOT NULL,
    source_event_id VARCHAR(128) NULL,
    punch_type VARCHAR(24) NOT NULL,
    punched_at_utc DATETIME(3) NOT NULL,
    timezone VARCHAR(64) NOT NULL,
    location_ciphertext VARBINARY(1024) NULL,
    device_ref VARCHAR(128) NULL,
    raw_payload_hash BINARY(32) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_punch_source_event (tenant_id, source_code, source_event_id),
    KEY idx_attendance_punches_employment_time (tenant_id, employment_id, punched_at_utc),
    KEY idx_attendance_punches_time (tenant_id, punched_at_utc)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE attendance_adjustments (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    original_punch_id BIGINT UNSIGNED NULL,
    requested_punch_type VARCHAR(24) NOT NULL,
    requested_punch_at_utc DATETIME(3) NOT NULL,
    reason_ciphertext VARBINARY(2048) NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'pending',
    workflow_instance_id BIGINT UNSIGNED NULL,
    decided_by_membership_id BIGINT UNSIGNED NULL,
    decided_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_attendance_adjustments_pending (tenant_id, status, created_at),
    KEY idx_attendance_adjustments_employment (tenant_id, employment_id, created_at),
    CONSTRAINT fk_attendance_adjustments_punch FOREIGN KEY (tenant_id, original_punch_id) REFERENCES attendance_punches (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE attendance_daily_results (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    work_date DATE NOT NULL,
    policy_version_id BIGINT UNSIGNED NOT NULL,
    scheduled_minutes INT UNSIGNED NOT NULL DEFAULT 0,
    worked_minutes INT UNSIGNED NOT NULL DEFAULT 0,
    late_minutes INT UNSIGNED NOT NULL DEFAULT 0,
    early_leave_minutes INT UNSIGNED NOT NULL DEFAULT 0,
    absence_minutes INT UNSIGNED NOT NULL DEFAULT 0,
    result_status VARCHAR(24) NOT NULL,
    calculation_version VARCHAR(64) NOT NULL,
    correction_no INT UNSIGNED NOT NULL DEFAULT 0,
    calculated_at DATETIME(3) NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_attendance_daily_result (tenant_id, employment_id, work_date, correction_no),
    KEY idx_attendance_daily_period (tenant_id, work_date, result_status),
    KEY idx_attendance_daily_employment (tenant_id, employment_id, work_date),
    CONSTRAINT fk_attendance_daily_policy_version FOREIGN KEY (tenant_id, policy_version_id) REFERENCES attendance_policy_versions (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE attendance_monthly_summaries (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    year_no SMALLINT UNSIGNED NOT NULL,
    month_no TINYINT UNSIGNED NOT NULL,
    worked_minutes INT UNSIGNED NOT NULL DEFAULT 0,
    overtime_minutes INT UNSIGNED NOT NULL DEFAULT 0,
    leave_minutes INT UNSIGNED NOT NULL DEFAULT 0,
    exception_days SMALLINT UNSIGNED NOT NULL DEFAULT 0,
    source_version BIGINT UNSIGNED NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    closed_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_attendance_monthly_summary (tenant_id, employment_id, year_no, month_no, source_version),
    KEY idx_attendance_monthly_period (tenant_id, year_no, month_no, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE leave_types (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(64) NOT NULL,
    name VARCHAR(128) NOT NULL,
    unit_code VARCHAR(16) NOT NULL DEFAULT 'minute',
    paid BOOLEAN NOT NULL DEFAULT TRUE,
    accrual_policy_json JSON NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_leave_types_code (tenant_id, code),
    KEY idx_leave_types_status (tenant_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE leave_accounts (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    leave_type_id BIGINT UNSIGNED NOT NULL,
    period_start DATE NOT NULL,
    period_end DATE NULL,
    granted_minutes BIGINT NOT NULL DEFAULT 0,
    used_minutes BIGINT NOT NULL DEFAULT 0,
    reserved_minutes BIGINT NOT NULL DEFAULT 0,
    balance_version BIGINT UNSIGNED NOT NULL DEFAULT 0,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_leave_account_period (tenant_id, employment_id, leave_type_id, period_start),
    KEY idx_leave_accounts_employee (tenant_id, employment_id, leave_type_id),
    CONSTRAINT fk_leave_accounts_type FOREIGN KEY (tenant_id, leave_type_id) REFERENCES leave_types (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE leave_ledger_entries (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    leave_account_id BIGINT UNSIGNED NOT NULL,
    entry_type VARCHAR(32) NOT NULL,
    delta_minutes BIGINT NOT NULL,
    balance_after_minutes BIGINT NOT NULL,
    source_type VARCHAR(48) NOT NULL,
    source_id BIGINT UNSIGNED NOT NULL,
    idempotency_key VARCHAR(128) NOT NULL,
    effective_at DATETIME(3) NOT NULL,
    actor_membership_id BIGINT UNSIGNED NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_leave_ledger_idempotency (tenant_id, idempotency_key),
    KEY idx_leave_ledger_account_time (tenant_id, leave_account_id, effective_at),
    CONSTRAINT fk_leave_ledger_account FOREIGN KEY (tenant_id, leave_account_id) REFERENCES leave_accounts (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE leave_applications (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    application_no VARCHAR(64) NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    leave_type_id BIGINT UNSIGNED NOT NULL,
    starts_at_utc DATETIME(3) NOT NULL,
    ends_at_utc DATETIME(3) NOT NULL,
    timezone VARCHAR(64) NOT NULL,
    requested_minutes INT UNSIGNED NOT NULL,
    reason_ciphertext VARBINARY(2048) NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    workflow_instance_id BIGINT UNSIGNED NULL,
    submitted_at DATETIME(3) NULL,
    decided_at DATETIME(3) NULL,
    version BIGINT UNSIGNED NOT NULL DEFAULT 1,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_leave_applications_no (tenant_id, application_no),
    KEY idx_leave_applications_employee (tenant_id, employment_id, starts_at_utc),
    KEY idx_leave_applications_status (tenant_id, status, created_at),
    CONSTRAINT fk_leave_applications_type FOREIGN KEY (tenant_id, leave_type_id) REFERENCES leave_types (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE leave_application_segments (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    leave_application_id BIGINT UNSIGNED NOT NULL,
    work_date DATE NOT NULL,
    segment_start_utc DATETIME(3) NOT NULL,
    segment_end_utc DATETIME(3) NOT NULL,
    minutes INT UNSIGNED NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_leave_application_segment (tenant_id, leave_application_id, work_date),
    CONSTRAINT fk_leave_segments_application FOREIGN KEY (tenant_id, leave_application_id) REFERENCES leave_applications (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE overtime_applications (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    application_no VARCHAR(64) NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    starts_at_utc DATETIME(3) NOT NULL,
    ends_at_utc DATETIME(3) NOT NULL,
    timezone VARCHAR(64) NOT NULL,
    requested_minutes INT UNSIGNED NOT NULL,
    approved_minutes INT UNSIGNED NULL,
    compensation_type VARCHAR(24) NOT NULL,
    reason_ciphertext VARBINARY(2048) NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    workflow_instance_id BIGINT UNSIGNED NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_overtime_application_no (tenant_id, application_no),
    KEY idx_overtime_employee_time (tenant_id, employment_id, starts_at_utc),
    KEY idx_overtime_status (tenant_id, status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE business_trip_applications (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    application_no VARCHAR(64) NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    destination_ciphertext VARBINARY(2048) NOT NULL,
    starts_at_utc DATETIME(3) NOT NULL,
    ends_at_utc DATETIME(3) NOT NULL,
    timezone VARCHAR(64) NOT NULL,
    purpose_ciphertext VARBINARY(2048) NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    workflow_instance_id BIGINT UNSIGNED NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_business_trip_application_no (tenant_id, application_no),
    KEY idx_business_trip_employment_time (tenant_id, employment_id, starts_at_utc),
    KEY idx_business_trip_status (tenant_id, status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- =========================================================
-- 5. Payroll
-- =========================================================

CREATE TABLE pay_components (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(64) NOT NULL,
    name VARCHAR(128) NOT NULL,
    component_type VARCHAR(32) NOT NULL,
    taxable BOOLEAN NOT NULL DEFAULT FALSE,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_pay_components_code (tenant_id, code),
    KEY idx_pay_components_type (tenant_id, component_type, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE pay_structures (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(64) NOT NULL,
    name VARCHAR(128) NOT NULL,
    version_no INT UNSIGNED NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    effective_from DATE NULL,
    effective_to DATE NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_pay_structures_version (tenant_id, code, version_no),
    KEY idx_pay_structures_status_effective (tenant_id, status, effective_from, effective_to)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE pay_structure_components (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    pay_structure_id BIGINT UNSIGNED NOT NULL,
    pay_component_id BIGINT UNSIGNED NOT NULL,
    sort_order SMALLINT UNSIGNED NOT NULL DEFAULT 0,
    calculation_rule_json JSON NULL,
    required BOOLEAN NOT NULL DEFAULT FALSE,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_pay_structure_component (tenant_id, pay_structure_id, pay_component_id),
    KEY idx_pay_structure_components_component (tenant_id, pay_component_id),
    CONSTRAINT fk_pay_structure_components_structure FOREIGN KEY (tenant_id, pay_structure_id) REFERENCES pay_structures (tenant_id, id),
    CONSTRAINT fk_pay_structure_components_component FOREIGN KEY (tenant_id, pay_component_id) REFERENCES pay_components (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE payroll_rule_sets (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(64) NOT NULL,
    version_no INT UNSIGNED NOT NULL,
    rules_json JSON NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    effective_from DATE NULL,
    effective_to DATE NULL,
    approved_by_membership_id BIGINT UNSIGNED NULL,
    approved_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_payroll_rule_set_version (tenant_id, code, version_no),
    KEY idx_payroll_rule_set_effective (tenant_id, status, effective_from, effective_to)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE compensation_records (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    pay_structure_id BIGINT UNSIGNED NOT NULL,
    compensation_ciphertext MEDIUMBLOB NOT NULL,
    currency_code CHAR(3) NOT NULL DEFAULT 'CNY',
    valid_from DATE NOT NULL,
    valid_to DATE NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    change_reason_code VARCHAR(48) NULL,
    approved_by_membership_id BIGINT UNSIGNED NULL,
    approved_at DATETIME(3) NULL,
    encryption_key_version VARCHAR(64) NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_compensation_employment_period (tenant_id, employment_id, valid_from, valid_to),
    CONSTRAINT fk_compensation_pay_structure FOREIGN KEY (tenant_id, pay_structure_id) REFERENCES pay_structures (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE employee_statutory_profiles (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    region_code VARCHAR(32) NOT NULL,
    profile_ciphertext MEDIUMBLOB NOT NULL,
    lookup_hashes_json JSON NULL,
    valid_from DATE NOT NULL,
    valid_to DATE NULL,
    encryption_key_version VARCHAR(64) NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_statutory_profile_employment (tenant_id, employment_id, valid_from, valid_to),
    KEY idx_statutory_profile_region (tenant_id, region_code, valid_from)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE regional_contribution_rules (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    region_code VARCHAR(32) NOT NULL,
    rule_code VARCHAR(64) NOT NULL,
    version_no INT UNSIGNED NOT NULL,
    parameters_json JSON NOT NULL,
    effective_from DATE NOT NULL,
    effective_to DATE NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    approved_by_membership_id BIGINT UNSIGNED NULL,
    approved_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_regional_rule_version (tenant_id, region_code, rule_code, version_no),
    KEY idx_regional_rule_effective (tenant_id, region_code, effective_from, effective_to)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE payroll_periods (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    year_no SMALLINT UNSIGNED NOT NULL,
    month_no TINYINT UNSIGNED NOT NULL,
    period_start DATE NOT NULL,
    period_end DATE NOT NULL,
    pay_date DATE NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'open',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_payroll_period_month (tenant_id, year_no, month_no),
    KEY idx_payroll_period_status (tenant_id, status, period_start)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE payroll_runs (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    payroll_period_id BIGINT UNSIGNED NOT NULL,
    run_no INT UNSIGNED NOT NULL,
    rule_set_id BIGINT UNSIGNED NOT NULL,
    calculator_version VARCHAR(64) NOT NULL,
    input_snapshot_ciphertext MEDIUMBLOB NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'queued',
    started_at DATETIME(3) NULL,
    completed_at DATETIME(3) NULL,
    approved_by_membership_id BIGINT UNSIGNED NULL,
    approved_at DATETIME(3) NULL,
    created_by_membership_id BIGINT UNSIGNED NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_payroll_run_number (tenant_id, payroll_period_id, run_no),
    KEY idx_payroll_runs_status (tenant_id, status, created_at),
    CONSTRAINT fk_payroll_runs_period FOREIGN KEY (tenant_id, payroll_period_id) REFERENCES payroll_periods (tenant_id, id),
    CONSTRAINT fk_payroll_runs_rules FOREIGN KEY (tenant_id, rule_set_id) REFERENCES payroll_rule_sets (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE payroll_run_employees (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    payroll_run_id BIGINT UNSIGNED NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    input_snapshot_ciphertext MEDIUMBLOB NOT NULL,
    result_totals_ciphertext MEDIUMBLOB NULL,
    currency_code CHAR(3) NOT NULL DEFAULT 'CNY',
    status VARCHAR(24) NOT NULL DEFAULT 'pending',
    calculation_error_code VARCHAR(64) NULL,
    calculated_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_payroll_run_employee (tenant_id, payroll_run_id, employment_id),
    KEY idx_payroll_run_employee_status (tenant_id, payroll_run_id, status),
    CONSTRAINT fk_payroll_run_employees_run FOREIGN KEY (tenant_id, payroll_run_id) REFERENCES payroll_runs (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE payroll_result_items (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    payroll_run_employee_id BIGINT UNSIGNED NOT NULL,
    component_code_snapshot VARCHAR(64) NOT NULL,
    component_name_snapshot VARCHAR(128) NOT NULL,
    component_type VARCHAR(32) NOT NULL,
    amount_ciphertext VARBINARY(1024) NOT NULL,
    currency_code CHAR(3) NOT NULL DEFAULT 'CNY',
    source_ref_type VARCHAR(48) NULL,
    source_ref_id BIGINT UNSIGNED NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_payroll_result_items_employee (tenant_id, payroll_run_employee_id, component_type),
    CONSTRAINT fk_payroll_result_items_employee FOREIGN KEY (tenant_id, payroll_run_employee_id) REFERENCES payroll_run_employees (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE payslips (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    payroll_run_employee_id BIGINT UNSIGNED NOT NULL,
    file_object_id BIGINT UNSIGNED NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'generated',
    generated_at DATETIME(3) NOT NULL,
    published_at DATETIME(3) NULL,
    viewed_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_payslip_run_employee (tenant_id, payroll_run_employee_id),
    KEY idx_payslips_status (tenant_id, status, generated_at),
    CONSTRAINT fk_payslips_run_employee FOREIGN KEY (tenant_id, payroll_run_employee_id) REFERENCES payroll_run_employees (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- =========================================================
-- 6. Performance and training
-- =========================================================

CREATE TABLE performance_cycles (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(64) NOT NULL,
    name VARCHAR(128) NOT NULL,
    cycle_type VARCHAR(24) NOT NULL,
    starts_on DATE NOT NULL,
    ends_on DATE NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_performance_cycles_code (tenant_id, code),
    KEY idx_performance_cycles_status_dates (tenant_id, status, starts_on, ends_on)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE performance_templates (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(64) NOT NULL,
    name VARCHAR(128) NOT NULL,
    version_no INT UNSIGNED NOT NULL,
    template_json JSON NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_performance_template_version (tenant_id, code, version_no)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE performance_template_sections (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    template_id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(64) NOT NULL,
    title VARCHAR(128) NOT NULL,
    section_type VARCHAR(32) NOT NULL,
    weight DECIMAL(7,4) NULL,
    sort_order SMALLINT UNSIGNED NOT NULL DEFAULT 0,
    config_json JSON NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_performance_template_section (tenant_id, template_id, code),
    CONSTRAINT fk_performance_sections_template FOREIGN KEY (tenant_id, template_id) REFERENCES performance_templates (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE performance_reviews (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    cycle_id BIGINT UNSIGNED NOT NULL,
    template_id BIGINT UNSIGNED NOT NULL,
    subject_employment_id BIGINT UNSIGNED NOT NULL,
    reviewer_membership_id BIGINT UNSIGNED NOT NULL,
    review_type VARCHAR(24) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    overall_rating_ciphertext VARBINARY(512) NULL,
    narrative_ciphertext MEDIUMBLOB NULL,
    submitted_at DATETIME(3) NULL,
    acknowledged_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_performance_review_participant (tenant_id, cycle_id, subject_employment_id, reviewer_membership_id, review_type),
    KEY idx_performance_reviews_subject (tenant_id, subject_employment_id, cycle_id),
    KEY idx_performance_reviews_reviewer (tenant_id, reviewer_membership_id, status),
    CONSTRAINT fk_performance_reviews_cycle FOREIGN KEY (tenant_id, cycle_id) REFERENCES performance_cycles (tenant_id, id),
    CONSTRAINT fk_performance_reviews_template FOREIGN KEY (tenant_id, template_id) REFERENCES performance_templates (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE performance_goals (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    review_id BIGINT UNSIGNED NOT NULL,
    title VARCHAR(255) NOT NULL,
    description_ciphertext MEDIUMBLOB NULL,
    target_json JSON NULL,
    result_json JSON NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    sort_order SMALLINT UNSIGNED NOT NULL DEFAULT 0,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_performance_goals_review (tenant_id, review_id, sort_order),
    CONSTRAINT fk_performance_goals_review FOREIGN KEY (tenant_id, review_id) REFERENCES performance_reviews (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE performance_ratings (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    review_id BIGINT UNSIGNED NOT NULL,
    section_id BIGINT UNSIGNED NOT NULL,
    rating_ciphertext VARBINARY(512) NULL,
    comments_ciphertext MEDIUMBLOB NULL,
    evidence_json JSON NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_performance_rating_section (tenant_id, review_id, section_id),
    CONSTRAINT fk_performance_ratings_review FOREIGN KEY (tenant_id, review_id) REFERENCES performance_reviews (tenant_id, id),
    CONSTRAINT fk_performance_ratings_section FOREIGN KEY (tenant_id, section_id) REFERENCES performance_template_sections (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE training_courses (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    course_code VARCHAR(64) NOT NULL,
    title VARCHAR(255) NOT NULL,
    description TEXT NULL,
    delivery_type VARCHAR(24) NOT NULL,
    duration_minutes INT UNSIGNED NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_training_courses_code (tenant_id, course_code),
    KEY idx_training_courses_status (tenant_id, status, title)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE training_sessions (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    course_id BIGINT UNSIGNED NOT NULL,
    session_code VARCHAR(64) NOT NULL,
    starts_at_utc DATETIME(3) NOT NULL,
    ends_at_utc DATETIME(3) NOT NULL,
    timezone VARCHAR(64) NOT NULL,
    capacity SMALLINT UNSIGNED NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'scheduled',
    file_object_id BIGINT UNSIGNED NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_training_session_code (tenant_id, session_code),
    KEY idx_training_sessions_schedule (tenant_id, starts_at_utc, status),
    CONSTRAINT fk_training_sessions_course FOREIGN KEY (tenant_id, course_id) REFERENCES training_courses (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE training_enrollments (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    session_id BIGINT UNSIGNED NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    enrollment_status VARCHAR(24) NOT NULL DEFAULT 'enrolled',
    attendance_status VARCHAR(24) NULL,
    completed_at DATETIME(3) NULL,
    result_ciphertext VARBINARY(1024) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_training_enrollment (tenant_id, session_id, employment_id),
    KEY idx_training_enrollments_employment (tenant_id, employment_id, enrollment_status),
    CONSTRAINT fk_training_enrollments_session FOREIGN KEY (tenant_id, session_id) REFERENCES training_sessions (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- =========================================================
-- 7. Workflow
-- =========================================================

CREATE TABLE workflow_definitions (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(64) NOT NULL,
    name VARCHAR(128) NOT NULL,
    description TEXT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    created_by_membership_id BIGINT UNSIGNED NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_workflow_definitions_code (tenant_id, code),
    KEY idx_workflow_definitions_status (tenant_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE workflow_versions (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    workflow_definition_id BIGINT UNSIGNED NOT NULL,
    version_no INT UNSIGNED NOT NULL,
    definition_json JSON NOT NULL,
    published_at DATETIME(3) NULL,
    created_by_membership_id BIGINT UNSIGNED NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_workflow_version (tenant_id, workflow_definition_id, version_no),
    CONSTRAINT fk_workflow_versions_definition FOREIGN KEY (tenant_id, workflow_definition_id) REFERENCES workflow_definitions (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE workflow_instances (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    workflow_version_id BIGINT UNSIGNED NOT NULL,
    subject_type VARCHAR(48) NOT NULL,
    subject_id BIGINT UNSIGNED NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'running',
    current_node_code VARCHAR(64) NULL,
    variables_ciphertext MEDIUMBLOB NULL,
    version BIGINT UNSIGNED NOT NULL DEFAULT 1,
    started_by_membership_id BIGINT UNSIGNED NULL,
    started_at DATETIME(3) NOT NULL,
    completed_at DATETIME(3) NULL,
    deadline_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_workflow_instances_subject (tenant_id, subject_type, subject_id),
    KEY idx_workflow_instances_status_deadline (tenant_id, status, deadline_at),
    CONSTRAINT fk_workflow_instances_version FOREIGN KEY (tenant_id, workflow_version_id) REFERENCES workflow_versions (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE workflow_tasks (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    workflow_instance_id BIGINT UNSIGNED NOT NULL,
    node_code VARCHAR(64) NOT NULL,
    task_type VARCHAR(32) NOT NULL,
    assignee_membership_id BIGINT UNSIGNED NULL,
    assignee_role_id BIGINT UNSIGNED NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'pending',
    version BIGINT UNSIGNED NOT NULL DEFAULT 1,
    due_at DATETIME(3) NULL,
    claimed_at DATETIME(3) NULL,
    completed_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_workflow_tasks_assignee (tenant_id, assignee_membership_id, status, created_at),
    KEY idx_workflow_tasks_instance (tenant_id, workflow_instance_id, status),
    KEY idx_workflow_tasks_due (tenant_id, status, due_at),
    CONSTRAINT fk_workflow_tasks_instance FOREIGN KEY (tenant_id, workflow_instance_id) REFERENCES workflow_instances (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE workflow_actions (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    workflow_instance_id BIGINT UNSIGNED NOT NULL,
    workflow_task_id BIGINT UNSIGNED NULL,
    actor_membership_id BIGINT UNSIGNED NULL,
    action_code VARCHAR(32) NOT NULL,
    comment_ciphertext VARBINARY(4096) NULL,
    payload_json JSON NULL,
    acted_at DATETIME(3) NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_workflow_actions_instance (tenant_id, workflow_instance_id, acted_at),
    KEY idx_workflow_actions_task (tenant_id, workflow_task_id, acted_at),
    CONSTRAINT fk_workflow_actions_instance FOREIGN KEY (tenant_id, workflow_instance_id) REFERENCES workflow_instances (tenant_id, id),
    CONSTRAINT fk_workflow_actions_task FOREIGN KEY (tenant_id, workflow_task_id) REFERENCES workflow_tasks (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- =========================================================
-- 8. AI, model configuration and knowledge
-- =========================================================

CREATE TABLE model_providers (
    id BIGINT UNSIGNED NOT NULL,
    provider_code VARCHAR(64) NOT NULL,
    display_name VARCHAR(128) NOT NULL,
    protocol_code VARCHAR(32) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (id),
    UNIQUE KEY uq_model_providers_code (provider_code)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE tenant_model_configs (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    provider_id BIGINT UNSIGNED NOT NULL,
    model_code VARCHAR(96) NOT NULL,
    endpoint_url VARCHAR(512) NULL,
    secret_ref VARCHAR(255) NULL,
    capabilities_json JSON NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    is_default BOOLEAN NOT NULL DEFAULT FALSE,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_tenant_model_config (tenant_id, provider_id, model_code),
    KEY idx_tenant_model_config_default (tenant_id, is_default, status),
    CONSTRAINT fk_tenant_model_config_provider FOREIGN KEY (provider_id) REFERENCES model_providers (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE ai_agents (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    agent_code VARCHAR(64) NOT NULL,
    name VARCHAR(128) NOT NULL,
    description TEXT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    created_by_membership_id BIGINT UNSIGNED NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_ai_agents_code (tenant_id, agent_code),
    KEY idx_ai_agents_status (tenant_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE ai_agent_versions (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    agent_id BIGINT UNSIGNED NOT NULL,
    version_no INT UNSIGNED NOT NULL,
    model_config_id BIGINT UNSIGNED NULL,
    model_config_snapshot_json JSON NULL,
    instructions_ciphertext MEDIUMBLOB NULL,
    configuration_json JSON NULL,
    risk_policy_json JSON NULL,
    configuration_hash BINARY(32) NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    published_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_ai_agent_version (tenant_id, agent_id, version_no),
    CONSTRAINT fk_ai_agent_versions_agent FOREIGN KEY (tenant_id, agent_id) REFERENCES ai_agents (tenant_id, id),
    CONSTRAINT fk_ai_agent_versions_model FOREIGN KEY (tenant_id, model_config_id) REFERENCES tenant_model_configs (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE ai_tools (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    tool_code VARCHAR(96) NOT NULL,
    version_no INT UNSIGNED NOT NULL,
    handler_build_ref VARCHAR(96) NOT NULL,
    owner_domain VARCHAR(64) NOT NULL,
    description VARCHAR(512) NOT NULL,
    input_schema_json JSON NOT NULL,
    output_schema_json JSON NOT NULL,
    permission_code VARCHAR(128) NOT NULL,
    risk_level VARCHAR(16) NOT NULL,
    confirmation_policy VARCHAR(32) NOT NULL,
    timeout_ms INT UNSIGNED NOT NULL DEFAULT 10000,
    idempotency_policy VARCHAR(24) NOT NULL DEFAULT 'required',
    audit_policy VARCHAR(24) NOT NULL DEFAULT 'full',
    data_classification VARCHAR(24) NOT NULL DEFAULT 'internal',
    max_batch_size SMALLINT UNSIGNED NOT NULL DEFAULT 1,
    definition_hash BINARY(32) NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'draft',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_ai_tools_code_version (tenant_id, tool_code, version_no),
    KEY idx_ai_tools_domain_status (tenant_id, owner_domain, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE ai_agent_tools (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    agent_version_id BIGINT UNSIGNED NOT NULL,
    tool_id BIGINT UNSIGNED NOT NULL,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    policy_override_json JSON NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_ai_agent_tool (tenant_id, agent_version_id, tool_id),
    CONSTRAINT fk_ai_agent_tools_version FOREIGN KEY (tenant_id, agent_version_id) REFERENCES ai_agent_versions (tenant_id, id),
    CONSTRAINT fk_ai_agent_tools_tool FOREIGN KEY (tenant_id, tool_id) REFERENCES ai_tools (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE ai_conversations (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    owner_membership_id BIGINT UNSIGNED NOT NULL,
    title_ciphertext VARBINARY(1024) NULL,
    channel_code VARCHAR(32) NOT NULL DEFAULT 'web',
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    retention_until DATETIME(3) NULL,
    last_message_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_ai_conversations_owner (tenant_id, owner_membership_id, updated_at),
    KEY idx_ai_conversations_retention (tenant_id, retention_until)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE ai_messages (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    conversation_id BIGINT UNSIGNED NOT NULL,
    sequence_no BIGINT UNSIGNED NOT NULL,
    message_role VARCHAR(24) NOT NULL,
    content_type VARCHAR(32) NOT NULL DEFAULT 'text',
    content_ciphertext MEDIUMBLOB NULL,
    content_hash BINARY(32) NULL,
    metadata_json JSON NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_ai_message_sequence (tenant_id, conversation_id, sequence_no),
    KEY idx_ai_messages_conversation_time (tenant_id, conversation_id, created_at),
    CONSTRAINT fk_ai_messages_conversation FOREIGN KEY (tenant_id, conversation_id) REFERENCES ai_conversations (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE ai_agent_runs (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    conversation_id BIGINT UNSIGNED NOT NULL,
    agent_version_id BIGINT UNSIGNED NOT NULL,
    initiating_membership_id BIGINT UNSIGNED NOT NULL,
    task_type VARCHAR(64) NOT NULL,
    idempotency_key VARCHAR(128) NOT NULL,
    configuration_hash BINARY(32) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'queued',
    input_snapshot_ciphertext MEDIUMBLOB NULL,
    context_manifest_ciphertext MEDIUMBLOB NULL,
    context_manifest_hash BINARY(32) NULL,
    result_summary_ciphertext MEDIUMBLOB NULL,
    retry_count SMALLINT UNSIGNED NOT NULL DEFAULT 0,
    max_retries SMALLINT UNSIGNED NOT NULL DEFAULT 3,
    deadline_at DATETIME(3) NULL,
    started_at DATETIME(3) NULL,
    completed_at DATETIME(3) NULL,
    error_code VARCHAR(64) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_ai_agent_run_idempotency (tenant_id, idempotency_key),
    KEY idx_ai_agent_runs_conversation (tenant_id, conversation_id, created_at),
    KEY idx_ai_agent_runs_status_deadline (tenant_id, status, deadline_at),
    CONSTRAINT fk_ai_agent_runs_conversation FOREIGN KEY (tenant_id, conversation_id) REFERENCES ai_conversations (tenant_id, id),
    CONSTRAINT fk_ai_agent_runs_version FOREIGN KEY (tenant_id, agent_version_id) REFERENCES ai_agent_versions (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE ai_agent_run_steps (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    agent_run_id BIGINT UNSIGNED NOT NULL,
    step_no INT UNSIGNED NOT NULL,
    step_type VARCHAR(32) NOT NULL,
    status VARCHAR(24) NOT NULL,
    input_summary_ciphertext MEDIUMBLOB NULL,
    output_summary_ciphertext MEDIUMBLOB NULL,
    started_at DATETIME(3) NULL,
    completed_at DATETIME(3) NULL,
    error_code VARCHAR(64) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_ai_agent_run_step (tenant_id, agent_run_id, step_no),
    KEY idx_ai_agent_run_steps_status (tenant_id, agent_run_id, status),
    CONSTRAINT fk_ai_agent_run_steps_run FOREIGN KEY (tenant_id, agent_run_id) REFERENCES ai_agent_runs (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE ai_run_events (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    agent_run_id BIGINT UNSIGNED NOT NULL,
    sequence_no BIGINT UNSIGNED NOT NULL,
    event_type VARCHAR(48) NOT NULL,
    payload_ciphertext MEDIUMBLOB NOT NULL,
    payload_hash BINARY(32) NOT NULL,
    expires_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_ai_run_event_sequence (tenant_id, agent_run_id, sequence_no),
    KEY idx_ai_run_events_expiry (tenant_id, expires_at),
    CONSTRAINT fk_ai_run_events_run FOREIGN KEY (tenant_id, agent_run_id) REFERENCES ai_agent_runs (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE ai_tool_invocations (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    agent_run_step_id BIGINT UNSIGNED NOT NULL,
    tool_id BIGINT UNSIGNED NOT NULL,
    call_no SMALLINT UNSIGNED NOT NULL DEFAULT 1,
    arguments_ciphertext MEDIUMBLOB NULL,
    arguments_hash BINARY(32) NULL,
    permission_code VARCHAR(128) NOT NULL,
    permission_decision VARCHAR(24) NOT NULL,
    permission_scope_hash BINARY(32) NULL,
    policy_version VARCHAR(64) NOT NULL,
    risk_level VARCHAR(16) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'pending',
    result_summary_ciphertext MEDIUMBLOB NULL,
    business_ref_type VARCHAR(48) NULL,
    business_ref_id BIGINT UNSIGNED NULL,
    idempotency_key VARCHAR(128) NOT NULL,
    error_code VARCHAR(64) NULL,
    started_at DATETIME(3) NULL,
    completed_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_ai_tool_invocation_call (tenant_id, agent_run_step_id, call_no),
    UNIQUE KEY uq_ai_tool_invocation_idempotency (tenant_id, tool_id, idempotency_key),
    KEY idx_ai_tool_invocations_tool_status (tenant_id, tool_id, status, created_at),
    CONSTRAINT fk_ai_tool_invocations_step FOREIGN KEY (tenant_id, agent_run_step_id) REFERENCES ai_agent_run_steps (tenant_id, id),
    CONSTRAINT fk_ai_tool_invocations_tool FOREIGN KEY (tenant_id, tool_id) REFERENCES ai_tools (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE ai_approval_requests (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    tool_invocation_id BIGINT UNSIGNED NOT NULL,
    requested_by_membership_id BIGINT UNSIGNED NOT NULL,
    approved_by_membership_id BIGINT UNSIGNED NULL,
    decision_type VARCHAR(24) NOT NULL DEFAULT 'user_confirmation',
    confirmation_token_hash BINARY(32) NOT NULL,
    action_hash BINARY(32) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'pending',
    expires_at DATETIME(3) NOT NULL,
    decided_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_ai_approval_token (tenant_id, confirmation_token_hash),
    KEY idx_ai_approval_pending (tenant_id, status, expires_at),
    CONSTRAINT fk_ai_approval_invocation FOREIGN KEY (tenant_id, tool_invocation_id) REFERENCES ai_tool_invocations (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE ai_memory_items (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    memory_scope VARCHAR(24) NOT NULL,
    memory_type VARCHAR(32) NOT NULL,
    sensitivity VARCHAR(24) NOT NULL DEFAULT 'internal',
    subject_membership_id BIGINT UNSIGNED NULL,
    source_conversation_id BIGINT UNSIGNED NULL,
    content_ciphertext MEDIUMBLOB NOT NULL,
    content_hash BINARY(32) NULL,
    retention_policy_code VARCHAR(64) NOT NULL,
    user_consented_at DATETIME(3) NULL,
    consent_policy_version VARCHAR(64) NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    expires_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_ai_memory_subject (tenant_id, memory_scope, subject_membership_id, status),
    KEY idx_ai_memory_expiry (tenant_id, expires_at, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE knowledge_bases (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    code VARCHAR(64) NOT NULL,
    name VARCHAR(128) NOT NULL,
    default_visibility VARCHAR(32) NOT NULL DEFAULT 'tenant',
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    created_by_membership_id BIGINT UNSIGNED NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_knowledge_bases_code (tenant_id, code),
    KEY idx_knowledge_bases_status (tenant_id, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE knowledge_documents (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    knowledge_base_id BIGINT UNSIGNED NOT NULL,
    file_object_id BIGINT UNSIGNED NOT NULL,
    document_title VARCHAR(255) NOT NULL,
    version_no INT UNSIGNED NOT NULL,
    visibility VARCHAR(32) NOT NULL,
    classification VARCHAR(32) NOT NULL DEFAULT 'internal',
    source_uri_ciphertext VARBINARY(1024) NULL,
    content_sha256 BINARY(32) NOT NULL,
    processing_status VARCHAR(24) NOT NULL DEFAULT 'queued',
    effective_from DATE NULL,
    effective_to DATE NULL,
    archived_at DATETIME(3) NULL,
    created_by_membership_id BIGINT UNSIGNED NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_knowledge_document_version (tenant_id, knowledge_base_id, content_sha256, version_no),
    KEY idx_knowledge_documents_base_status (tenant_id, knowledge_base_id, processing_status),
    KEY idx_knowledge_documents_effective (tenant_id, knowledge_base_id, effective_from, effective_to),
    CONSTRAINT fk_knowledge_documents_base FOREIGN KEY (tenant_id, knowledge_base_id) REFERENCES knowledge_bases (tenant_id, id),
    CONSTRAINT fk_knowledge_documents_file FOREIGN KEY (tenant_id, file_object_id) REFERENCES file_objects (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE knowledge_document_acl (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    document_id BIGINT UNSIGNED NOT NULL,
    principal_type VARCHAR(24) NOT NULL,
    principal_id BIGINT UNSIGNED NOT NULL,
    permission_code VARCHAR(24) NOT NULL DEFAULT 'read',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_knowledge_document_principal (tenant_id, document_id, principal_type, principal_id, permission_code),
    KEY idx_knowledge_acl_principal (tenant_id, principal_type, principal_id, permission_code),
    CONSTRAINT fk_knowledge_acl_document FOREIGN KEY (tenant_id, document_id) REFERENCES knowledge_documents (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE knowledge_chunks (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    document_id BIGINT UNSIGNED NOT NULL,
    chunk_index INT UNSIGNED NOT NULL,
    chunk_text_ciphertext MEDIUMBLOB NOT NULL,
    source_page SMALLINT UNSIGNED NULL,
    source_offset_start INT UNSIGNED NULL,
    source_offset_end INT UNSIGNED NULL,
    vector_store_code VARCHAR(32) NOT NULL,
    vector_ref VARCHAR(191) NOT NULL,
    embedding_model_code VARCHAR(96) NOT NULL,
    metadata_json JSON NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'active',
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_knowledge_chunk_index (tenant_id, document_id, chunk_index),
    UNIQUE KEY uq_knowledge_vector_ref (tenant_id, vector_store_code, vector_ref),
    KEY idx_knowledge_chunks_document_status (tenant_id, document_id, status),
    CONSTRAINT fk_knowledge_chunks_document FOREIGN KEY (tenant_id, document_id) REFERENCES knowledge_documents (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE ai_usage_records (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    agent_run_id BIGINT UNSIGNED NULL,
    provider_code VARCHAR(64) NOT NULL,
    model_code VARCHAR(96) NOT NULL,
    input_tokens BIGINT UNSIGNED NOT NULL DEFAULT 0,
    output_tokens BIGINT UNSIGNED NOT NULL DEFAULT 0,
    cached_tokens BIGINT UNSIGNED NOT NULL DEFAULT 0,
    estimated_cost DECIMAL(18,8) NULL,
    duration_ms INT UNSIGNED NULL,
    status VARCHAR(24) NOT NULL,
    occurred_at DATETIME(3) NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_ai_usage_time (tenant_id, occurred_at),
    KEY idx_ai_usage_model_time (tenant_id, provider_code, model_code, occurred_at),
    KEY idx_ai_usage_run (tenant_id, agent_run_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE ai_guardrail_events (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    agent_run_id BIGINT UNSIGNED NULL,
    event_type VARCHAR(48) NOT NULL,
    policy_code VARCHAR(64) NOT NULL,
    decision VARCHAR(24) NOT NULL,
    evidence_hash BINARY(32) NULL,
    safe_summary_ciphertext VARBINARY(4096) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_ai_guardrail_run (tenant_id, agent_run_id, created_at),
    KEY idx_ai_guardrail_policy (tenant_id, policy_code, decision, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE ai_feedback (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    conversation_id BIGINT UNSIGNED NOT NULL,
    message_id BIGINT UNSIGNED NULL,
    submitted_by_membership_id BIGINT UNSIGNED NOT NULL,
    rating SMALLINT NULL,
    feedback_ciphertext VARBINARY(4096) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_ai_feedback_conversation (tenant_id, conversation_id, created_at),
    KEY idx_ai_feedback_message (tenant_id, message_id),
    CONSTRAINT fk_ai_feedback_conversation FOREIGN KEY (tenant_id, conversation_id) REFERENCES ai_conversations (tenant_id, id),
    CONSTRAINT fk_ai_feedback_message FOREIGN KEY (tenant_id, message_id) REFERENCES ai_messages (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE ai_evaluation_runs (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    suite_code VARCHAR(64) NOT NULL,
    dataset_version VARCHAR(64) NOT NULL,
    agent_version_id BIGINT UNSIGNED NOT NULL,
    model_code VARCHAR(96) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'queued',
    aggregate_metrics_json JSON NULL,
    started_at DATETIME(3) NULL,
    completed_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_ai_evaluation_runs_status (tenant_id, suite_code, status, created_at),
    CONSTRAINT fk_ai_evaluation_runs_agent_version FOREIGN KEY (tenant_id, agent_version_id) REFERENCES ai_agent_versions (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE ai_evaluation_cases (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    evaluation_run_id BIGINT UNSIGNED NOT NULL,
    case_ref VARCHAR(128) NOT NULL,
    input_ciphertext MEDIUMBLOB NULL,
    expected_output_ciphertext MEDIUMBLOB NULL,
    actual_output_ciphertext MEDIUMBLOB NULL,
    score_json JSON NULL,
    status VARCHAR(24) NOT NULL,
    error_code VARCHAR(64) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_ai_evaluation_case (tenant_id, evaluation_run_id, case_ref),
    CONSTRAINT fk_ai_evaluation_cases_run FOREIGN KEY (tenant_id, evaluation_run_id) REFERENCES ai_evaluation_runs (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- =========================================================
-- 9. Notifications, audit, outbox and idempotency
-- =========================================================

CREATE TABLE notifications (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    recipient_membership_id BIGINT UNSIGNED NOT NULL,
    channel_code VARCHAR(24) NOT NULL DEFAULT 'in_app',
    template_code VARCHAR(64) NULL,
    title_ciphertext VARBINARY(1024) NULL,
    body_ciphertext MEDIUMBLOB NULL,
    business_ref_type VARCHAR(48) NULL,
    business_ref_id BIGINT UNSIGNED NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'queued',
    scheduled_at DATETIME(3) NULL,
    sent_at DATETIME(3) NULL,
    read_at DATETIME(3) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_notifications_recipient_status (tenant_id, recipient_membership_id, status, created_at),
    KEY idx_notifications_delivery (tenant_id, status, scheduled_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE audit_events (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    actor_type VARCHAR(24) NOT NULL,
    actor_id BIGINT UNSIGNED NULL,
    actor_membership_id BIGINT UNSIGNED NULL,
    action_code VARCHAR(96) NOT NULL,
    resource_type VARCHAR(64) NOT NULL,
    resource_id BIGINT UNSIGNED NULL,
    outcome VARCHAR(24) NOT NULL,
    request_id VARCHAR(96) NULL,
    trace_id VARCHAR(96) NULL,
    source_ip VARBINARY(16) NULL,
    before_diff_ciphertext MEDIUMBLOB NULL,
    after_diff_ciphertext MEDIUMBLOB NULL,
    occurred_at DATETIME(3) NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_audit_resource_time (tenant_id, resource_type, resource_id, occurred_at),
    KEY idx_audit_actor_time (tenant_id, actor_membership_id, occurred_at),
    KEY idx_audit_action_time (tenant_id, action_code, occurred_at),
    KEY idx_audit_request (tenant_id, request_id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE outbox_events (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    event_id BINARY(16) NOT NULL,
    aggregate_type VARCHAR(64) NOT NULL,
    aggregate_id BIGINT UNSIGNED NOT NULL,
    aggregate_version BIGINT UNSIGNED NOT NULL,
    event_type VARCHAR(96) NOT NULL,
    event_version SMALLINT UNSIGNED NOT NULL DEFAULT 1,
    correlation_id BINARY(16) NULL,
    causation_id BINARY(16) NULL,
    payload_json JSON NOT NULL,
    occurred_at DATETIME(3) NOT NULL,
    published_at DATETIME(3) NULL,
    publish_attempts SMALLINT UNSIGNED NOT NULL DEFAULT 0,
    last_error_code VARCHAR(64) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_outbox_event_id (tenant_id, event_id),
    KEY idx_outbox_pending (tenant_id, published_at, created_at),
    KEY idx_outbox_aggregate (tenant_id, aggregate_type, aggregate_id, aggregate_version)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE event_inbox (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    consumer_code VARCHAR(96) NOT NULL,
    event_source VARCHAR(191) NOT NULL,
    event_id BINARY(16) NOT NULL,
    event_type VARCHAR(128) NOT NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'processing',
    processed_at DATETIME(3) NULL,
    last_error_code VARCHAR(64) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_event_inbox_consumer_event (tenant_id, consumer_code, event_source, event_id),
    KEY idx_event_inbox_status (tenant_id, consumer_code, status, created_at)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE idempotency_records (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    actor_membership_id BIGINT UNSIGNED NULL,
    operation_code VARCHAR(96) NOT NULL,
    idempotency_key VARCHAR(128) NOT NULL,
    request_hash BINARY(32) NOT NULL,
    response_status SMALLINT UNSIGNED NULL,
    response_ref_type VARCHAR(48) NULL,
    response_ref_id BIGINT UNSIGNED NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'processing',
    expires_at DATETIME(3) NOT NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_idempotency_operation (tenant_id, operation_code, idempotency_key),
    KEY idx_idempotency_expiry (tenant_id, expires_at, status)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

CREATE TABLE certificate_requests (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    employment_id BIGINT UNSIGNED NOT NULL,
    certificate_type VARCHAR(48) NOT NULL,
    purpose_ciphertext VARBINARY(2048) NULL,
    status VARCHAR(24) NOT NULL DEFAULT 'submitted',
    issued_no VARCHAR(64) NULL,
    issued_at DATETIME(3) NULL,
    issued_by_membership_id BIGINT UNSIGNED NULL,
    valid_from DATE NULL,
    valid_to DATE NULL,
    rejected_reason_ciphertext VARBINARY(2048) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_certificate_requests_employment (tenant_id, employment_id, created_at),
    KEY idx_certificate_requests_status (tenant_id, status, created_at),
    UNIQUE KEY uq_certificate_issued_no (tenant_id, issued_no),
    CONSTRAINT fk_certificate_requests_employment FOREIGN KEY (tenant_id, employment_id) REFERENCES employments (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- 通知配置(迁移 0011 新建表,基线同步)。
CREATE TABLE notification_settings (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    category_code VARCHAR(48) NOT NULL,
    enabled TINYINT(1) NOT NULL DEFAULT 1,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    updated_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3) ON UPDATE CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    UNIQUE KEY uq_notification_settings_category (tenant_id, category_code),
    CONSTRAINT fk_notification_settings_tenant FOREIGN KEY (tenant_id) REFERENCES tenants (id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;

-- 绩效面谈记录:一次评价可有多条面谈,内容加密存储并保留历史。
CREATE TABLE performance_interview_notes (
    tenant_id BIGINT UNSIGNED NOT NULL,
    id BIGINT UNSIGNED NOT NULL,
    review_id BIGINT UNSIGNED NOT NULL,
    interviewed_at DATE NOT NULL,
    interviewer_membership_id BIGINT UNSIGNED NOT NULL,
    summary_ciphertext VARBINARY(4096) NULL,
    agreements_ciphertext VARBINARY(4096) NULL,
    next_steps_ciphertext VARBINARY(4096) NULL,
    created_at DATETIME(3) NOT NULL DEFAULT CURRENT_TIMESTAMP(3),
    PRIMARY KEY (tenant_id, id),
    KEY idx_performance_interview_notes_review (tenant_id, review_id, interviewed_at),
    CONSTRAINT fk_performance_interview_notes_review FOREIGN KEY (tenant_id, review_id) REFERENCES performance_reviews (tenant_id, id)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COLLATE=utf8mb4_0900_ai_ci;
