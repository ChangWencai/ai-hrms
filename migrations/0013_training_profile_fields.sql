-- 培训域字段补齐(PRD TRAIN-001/002/004):
--   1) 课程讲师:TRAIN-001 要求课程含「讲师」。
--   2) 场次培训目标:TRAIN-002 要求培训计划含「培训目标」。
--   3) 学习时长:TRAIN-004 要求学习记录含「学习时长」(分钟)。
-- 只新增列,不改动已有数据;已有行取 NULL 表示未填写。
ALTER TABLE training_courses
    ADD COLUMN instructor_name_ciphertext VARBINARY(512) NULL AFTER duration_minutes;

ALTER TABLE training_sessions
    ADD COLUMN objectives_ciphertext VARBINARY(2048) NULL AFTER capacity;

ALTER TABLE training_enrollments
    ADD COLUMN learned_minutes INT UNSIGNED NULL AFTER attendance_status;
