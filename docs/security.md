# Security

Registration sets the customer role at the database default. A seller or admin is provisioned through the local demo seed. Passwords use bcrypt and are never returned in API responses. Production cookie settings default to Secure. Local Compose serves only on loopback over HTTP and uses the development setting in `.env`.

Access JWTs expire after ten minutes. A refresh session has a seven-day absolute lifetime. Refresh secrets are generated randomly and stored as digests. Rotation records previous tokens and revokes the entire session family on reuse. Row and advisory locks serialize password changes with session creation, and refresh rotation with reuse detection. Already issued access tokens expire naturally after logout or password change.

Cookies are HttpOnly with SameSite Strict and scoped to the API. Mutations require a custom same-origin header. Cross-origin credentialed requests have no CORS allowance. Resource handlers filter ownership, and the backing pools use separate role grants in Compose. Redis login and registration limits fail closed when Redis is unavailable. The local same-origin proxy can share an authentication rate limit bucket among its callers.

For a shared environment, configure TLS, protect internal DNS and networks, use a secret store, replace demo accounts, and introduce per-service broker identities. Shared JWT signing and the local broker account are deliberate local deployment choices. Access tokens are stateless and refresh throttling currently relies on session validity. Raw payment-card details are unnecessary for the simulation.
