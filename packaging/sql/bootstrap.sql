-- Creates the EasyDNS management database and its account. The account
-- authenticates with unix_socket: only the OS user "easydns" can use it.
CREATE DATABASE IF NOT EXISTS easydns CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci;
CREATE USER IF NOT EXISTS 'easydns'@'localhost' IDENTIFIED VIA unix_socket;
GRANT ALL PRIVILEGES ON easydns.* TO 'easydns'@'localhost';
FLUSH PRIVILEGES;
