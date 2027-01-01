-- Control questionnaire items and risk findings for SaaS vendor security
-- reviews. Leading column is workspace so sdk/database enables and forces
-- row-level security policy railgrid_workspace on this table.
CREATE TABLE vendor_assessments (
    workspace text NOT NULL,
    id text NOT NULL,
    review_uid text NOT NULL,
    review_name text NOT NULL,
    vendor_uid text NOT NULL,
    vendor_name text NOT NULL,
    control_code text NOT NULL,
    domain text NOT NULL CHECK (domain IN ('access', 'encryption', 'compliance', 'privacy', 'availability', 'incident_response')),
    question text NOT NULL,
    result text NOT NULL DEFAULT 'pending' CHECK (result IN ('pending', 'pass', 'fail', 'na')),
    severity text NOT NULL DEFAULT 'medium' CHECK (severity IN ('critical', 'high', 'medium', 'low')),
    finding_note text NOT NULL DEFAULT '',
    remediation_due text NOT NULL DEFAULT '',
    remediation_status text NOT NULL DEFAULT 'none' CHECK (remediation_status IN ('none', 'open', 'mitigated', 'accepted')),
    assessed_by text NOT NULL DEFAULT '',
    assessed_at timestamptz,
    PRIMARY KEY (workspace, id),
    UNIQUE (workspace, review_uid, control_code)
);

CREATE INDEX vendor_assessments_by_review ON vendor_assessments (workspace, review_uid, control_code);
CREATE INDEX vendor_assessments_by_vendor ON vendor_assessments (workspace, vendor_uid, remediation_status);
CREATE INDEX vendor_assessments_by_remediation ON vendor_assessments (workspace, remediation_status, severity);
