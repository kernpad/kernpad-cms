-- reset chain baseline (pre-release upgrade; hashes from older builds are not comparable)
UPDATE kp_audit SET prev_hash = NULL, entry_hash = NULL;
