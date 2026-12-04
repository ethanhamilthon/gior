//! A one-shot HTTP server for the protocol tests: answers one request with a canned reply
//! and hands back what it received.

use tokio::io::{AsyncBufReadExt, AsyncReadExt, AsyncWriteExt, BufReader};
use tokio::net::TcpListener;
use tokio::task::JoinHandle;

/// What the server got: the header lines (lowercased) and the body.
pub struct Received {
    pub headers: Vec<String>,
    pub body: String,
}

/// Its base URL and the handle that yields the request.
pub async fn serve(
    status: &str,
    content_type: &str,
    headers: &str,
    body: &str,
) -> (String, JoinHandle<Received>) {
    let listener = TcpListener::bind("127.0.0.1:0").await.unwrap();
    let base_url = format!("http://{}", listener.local_addr().unwrap());
    let response = format!(
        "HTTP/1.1 {status}\r\nContent-Type: {content_type}\r\nContent-Length: {}\r\n{headers}\r\n{body}",
        body.len(),
    );
    let server = tokio::spawn(async move {
        let (socket, _) = listener.accept().await.unwrap();
        let mut socket = BufReader::new(socket);
        let (mut body_len, mut lines) = (0, vec![]);
        loop {
            let mut line = String::new();
            assert_ne!(socket.read_line(&mut line).await.unwrap(), 0);
            if line == "\r\n" {
                break;
            }
            if let Some((key, value)) = line.split_once(':')
                && key.eq_ignore_ascii_case("content-length")
            {
                body_len = value.trim().parse().unwrap();
            }
            lines.push(line.trim().to_lowercase());
        }
        let mut body = vec![0; body_len];
        socket.read_exact(&mut body).await.unwrap();
        socket
            .get_mut()
            .write_all(response.as_bytes())
            .await
            .unwrap();
        Received {
            headers: lines,
            body: String::from_utf8(body).unwrap(),
        }
    });
    (base_url, server)
}
