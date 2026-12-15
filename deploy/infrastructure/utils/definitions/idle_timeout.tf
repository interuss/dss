variable "idle_timeout" {
  type        = string
  default     = ""
  description = <<-EOT
  Maximum amount of time the core-service waits for the next request on an idle keep-alive connection.
  Should be greater than the idle timeout of the load balancer in front of the core-service.
  The core-service default is used when empty.

  Example: `90s`
  EOT
}
