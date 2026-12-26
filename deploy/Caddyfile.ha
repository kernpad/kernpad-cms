{
	admin off
	grace_period 20s
}

(kernpad_backend) {
	encode zstd gzip
	reverse_proxy kernpad-a:8080 kernpad-b:8080 {
		lb_policy round_robin
		lb_try_duration 10s
		lb_try_interval 250ms
		health_uri /healthz
		health_interval 2s
		health_timeout 2s
		fail_duration 5s
		max_fails 1
		header_up X-Real-IP {remote_host}
	}
}

:80 {
	import kernpad_backend
}

:9000 {
	reverse_proxy rustfs:9000
}
