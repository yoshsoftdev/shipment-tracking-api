INSERT INTO drivers VALUES (1,'DM-Andi'),(2,'DM-Budi'),(3,'DM-Citra'),(4,'DM-Dewi'),(5,'DM-Eko');

-- id, origin, destination, kg, driver, status, created_at, promised_at, delivered_at  (UTC)
INSERT INTO shipments VALUES
-- Oktober 2026
( 1,'Jakarta','Surabaya',120,1,'delivered','2026-10-02 01:00+00','2026-10-04 10:00+00','2026-10-04 09:00+00'),
( 2,'Jakarta','Surabaya', 80,1,'delivered','2026-10-05 01:00+00','2026-10-07 10:00+00','2026-10-07 12:00+00'),
( 3,'Jakarta','Bandung', 40,2,'delivered','2026-10-06 01:00+00','2026-10-07 10:00+00','2026-10-07 10:00+00'),
( 4,'Jakarta','Bandung', 55,2,'delivered','2026-10-08 01:00+00','2026-10-09 10:00+00','2026-10-09 08:00+00'),
( 5,'Jakarta','Bandung', 60,3,'delivered','2026-10-10 01:00+00','2026-10-11 10:00+00','2026-10-12 02:00+00'),
( 6,'Surabaya','Jakarta',90,3,'cancelled','2026-10-11 01:00+00','2026-10-13 10:00+00',NULL),
( 7,'Surabaya','Jakarta',70,4,'delivered','2026-10-12 01:00+00','2026-10-14 10:00+00','2026-10-14 07:00+00'),
( 8,'Surabaya','Jakarta',75,4,'in_transit','2026-10-28 01:00+00','2026-10-30 10:00+00',NULL),
-- Batas bulan WIB: delivered 2026-10-31 17:30 UTC = 2026-11-01 00:30 WIB -> masuk NOVEMBER (WIB)
( 9,'Jakarta','Surabaya',100,5,'delivered','2026-10-29 01:00+00','2026-11-01 10:00+00','2026-10-31 17:30+00'),
-- November 2026
(10,'Jakarta','Surabaya', 95,1,'delivered','2026-11-02 01:00+00','2026-11-04 10:00+00','2026-11-04 11:00+00'),
(11,'Jakarta','Surabaya', 50,1,'delivered','2026-11-03 01:00+00','2026-11-05 10:00+00','2026-11-05 09:00+00'),
(12,'Jakarta','Bandung', 30,2,'delivered','2026-11-04 01:00+00','2026-11-05 10:00+00','2026-11-05 09:30+00'),
(13,'Jakarta','Bandung', 35,3,'delivered','2026-11-05 01:00+00','2026-11-06 10:00+00','2026-11-06 09:00+00'),
(14,'Jakarta','Bandung', 45,3,'delivered','2026-11-06 01:00+00','2026-11-07 10:00+00','2026-11-07 09:00+00'),
(15,'Surabaya','Jakarta',65,4,'delivered','2026-11-07 01:00+00','2026-11-09 10:00+00','2026-11-09 09:00+00'),
(16,'Surabaya','Jakarta',85,4,'delivered','2026-11-08 01:00+00','2026-11-10 10:00+00','2026-11-10 13:00+00'),
(17,'Surabaya','Jakarta',20,5,'picked_up','2026-11-15 01:00+00','2026-11-17 10:00+00',NULL),
(18,'Jakarta','Surabaya',20,NULL,'created','2026-11-17 01:00+00','2026-11-19 10:00+00',NULL);
