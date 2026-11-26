# Third-party licenses and assets

The [MIT license](../LICENSE) covers the original CommerceHub source and documentation. Dependencies are fetched through the Go and npm lockfiles or from their upstream container registries. Each dependency retains its own license and notices.

For exact versions, see [go.mod](../go.mod) and [package-lock.json](../package-lock.json). The npm lockfile records upstream SPDX identifiers, including the separate licenses of platform-specific image-processing dependencies. The Go modules carry their license texts in their upstream distributions. The RabbitMQ Go client is under the BSD 2-Clause license, and the upstream Go standard libraries and extended packages carry Go project notices. Swagger UI is loaded from a CDN under its [Apache 2.0 license and upstream notices](https://github.com/swagger-api/swagger-ui#license). The optional load probe imports the pinned [k6 utility module](https://jslib.k6.io/k6-utils/1.4.0/index.js) at runtime.

The repository distributes project source and lockfiles. Vendored packages, container image exports and compiled dependency bundles are excluded from this source distribution. When redistributing a built image or bundle, preserve applicable upstream texts and notices and follow the corresponding redistribution terms.

The four category illustrations were generated for this project. The screenshots are captures of CommerceHub running with synthetic demo data.
