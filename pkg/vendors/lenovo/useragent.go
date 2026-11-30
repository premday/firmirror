package lenovo

// UserAgent is what the requests to Lenovo say they are. Lenovo's sites filter
// clients they do not know, and agreed to a user agent that starts like a
// browser's, as long as it names firmirror. It follows the convention of crawlers
// that name themselves: a browser style product token, then the real client in
// the compatible comment. Every other vendor is read with the default one.
const UserAgent = "Mozilla/5.0 (X11; Linux x86_64; compatible; firmirror; +https://github.com/premday/firmirror)"
