-- Renders and keyframe thumbnails for every VideoProject of every workspace
-- that bound the Railframe add-on. Every table has a workspace column: the SDK
-- scopes each statement to the workspace it is made for (sdk/database).
CREATE TABLE renders (
    workspace text NOT NULL,
    id text NOT NULL,
    video_project_uid text NOT NULL,
    video_project text NOT NULL,
    composition_id text NOT NULL,
    -- 'mp4-client' | 'storyboard'
    mode text NOT NULL,
    fps int NOT NULL CHECK (fps > 0),
    width int NOT NULL CHECK (width > 0),
    height int NOT NULL CHECK (height > 0),
    duration_frames int NOT NULL CHECK (duration_frames > 0),
    codec text,
    file_size_bytes bigint,
    props_json jsonb,
    created_by text,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id)
);

CREATE INDEX renders_by_project ON renders (workspace, video_project, created_at DESC);

CREATE TABLE keyframes (
    workspace text NOT NULL,
    id text NOT NULL,
    render_id text NOT NULL,
    video_project text NOT NULL,
    composition_id text NOT NULL,
    frame int NOT NULL CHECK (frame >= 0),
    media_type text NOT NULL,
    image_bytes bytea NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (workspace, id),
    FOREIGN KEY (workspace, render_id) REFERENCES renders (workspace, id) ON DELETE CASCADE
);

CREATE INDEX keyframes_by_render ON keyframes (workspace, render_id, frame ASC);
