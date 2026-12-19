-- 107: retire the machine-translation subsystem together with the translation
-- page (see 106). sys_translate_cache cached provider results for
-- POST /api/system/translations/translate; nothing reads it anymore.
DROP TABLE IF EXISTS sys_translate_cache;
