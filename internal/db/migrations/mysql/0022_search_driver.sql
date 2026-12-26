ALTER TABLE kp_content ADD FULLTEXT INDEX ft_content_search (title, excerpt, content_raw);
