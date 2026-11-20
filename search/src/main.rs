//! Сервис search для AniDale: полнотекстовый поиск на tantivy по gRPC (proto/search/v1/search.proto).
//!
//! Индекс — производная от базы: Go-сервер присылает изменения и при расхождении переиндексирует вид целиком,
//! поэтому каталог индекса можно в любой момент удалить.
//!
//! Окружение:
//!   SEARCH_DIR    каталог индекса, обязательно
//!   SEARCH_ADDR   адрес gRPC, по умолчанию 127.0.0.1:50052 — только локальная машина

mod index;

use std::path::PathBuf;
use std::sync::Arc;

use tonic::{Request, Response, Status};

pub mod pb {
    tonic::include_proto!("search.v1");
}

use pb::search_server::{Search, SearchServer};

fn log(level: &str, message: impl AsRef<str>) {
    let secs = std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map(|d| d.as_secs())
        .unwrap_or(0);
    let (h, m, s) = ((secs / 3600) % 24, (secs / 60) % 60, secs % 60);
    eprintln!("{h:02}:{m:02}:{s:02}Z {level} {}", message.as_ref());
}

struct Service {
    index: Arc<index::SearchIndex>,
    /// Метка этого запуска: Go-сервер по ней замечает перезапуск и сверяет индекс заново.
    instance: String,
}

fn status(e: index::Error) -> Status {
    match e {
        index::Error::BadRequest(m) => Status::invalid_argument(m),
        index::Error::Internal(m) => {
            log("ERROR", &m);
            Status::internal(m)
        }
    }
}

fn id(v: i64) -> Result<u64, Status> {
    u64::try_from(v).map_err(|_| Status::invalid_argument("отрицательный id"))
}

impl Service {
    /// Работа с индексом блокирующая (диск, слияние сегментов): уводим её с потоков tokio.
    async fn blocking<T: Send + 'static>(
        &self,
        work: impl FnOnce(&index::SearchIndex) -> Result<T, index::Error> + Send + 'static,
    ) -> Result<T, Status> {
        let index = self.index.clone();
        tokio::task::spawn_blocking(move || work(&index))
            .await
            .map_err(|e| Status::internal(e.to_string()))?
            .map_err(status)
    }
}

#[tonic::async_trait]
impl Search for Service {
    async fn upsert(
        &self,
        request: Request<pb::UpsertRequest>,
    ) -> Result<Response<pb::UpsertResponse>, Status> {
        let docs = request
            .into_inner()
            .docs
            .into_iter()
            .map(|d| {
                Ok(index::Doc {
                    kind: d.kind,
                    id: id(d.id)?,
                    title: d.title,
                    body: d.body,
                })
            })
            .collect::<Result<Vec<_>, Status>>()?;
        self.blocking(move |ix| ix.upsert(docs)).await?;
        Ok(Response::new(pb::UpsertResponse {}))
    }

    async fn delete(
        &self,
        request: Request<pb::DeleteRequest>,
    ) -> Result<Response<pb::DeleteResponse>, Status> {
        let r = request.into_inner();
        let ids = r.ids.into_iter().map(id).collect::<Result<Vec<_>, _>>()?;
        self.blocking(move |ix| ix.delete(&r.kind, &ids)).await?;
        Ok(Response::new(pb::DeleteResponse {}))
    }

    async fn clear(
        &self,
        request: Request<pb::ClearRequest>,
    ) -> Result<Response<pb::ClearResponse>, Status> {
        let kind = request.into_inner().kind;
        self.blocking(move |ix| ix.clear(&kind)).await?;
        Ok(Response::new(pb::ClearResponse {}))
    }

    async fn query(
        &self,
        request: Request<pb::QueryRequest>,
    ) -> Result<Response<pb::QueryResponse>, Status> {
        let r = request.into_inner();
        let ids = self
            .blocking(move |ix| ix.query(&r.kind, &r.text, r.limit as usize))
            .await?;
        Ok(Response::new(pb::QueryResponse {
            ids: ids.into_iter().map(|v| v as i64).collect(),
        }))
    }

    async fn stats(
        &self,
        _: Request<pb::StatsRequest>,
    ) -> Result<Response<pb::StatsResponse>, Status> {
        let docs = self
            .blocking(|ix| {
                index::KINDS
                    .iter()
                    .map(|k| Ok((k.to_string(), ix.count(k)?)))
                    .collect()
            })
            .await?;
        Ok(Response::new(pb::StatsResponse {
            docs,
            instance: self.instance.clone(),
        }))
    }
}

#[tokio::main]
async fn main() -> Result<(), Box<dyn std::error::Error>> {
    let dir = PathBuf::from(
        std::env::var("SEARCH_DIR").map_err(|_| "задайте SEARCH_DIR — каталог индекса")?,
    );
    let addr = std::env::var("SEARCH_ADDR")
        .unwrap_or_else(|_| "127.0.0.1:50052".into())
        .parse()?;
    let index = index::SearchIndex::open(&dir).map_err(|e| format!("индекс: {e:?}"))?;
    log(
        "INFO",
        format!("search слушает {addr}, индекс {}", dir.display()),
    );
    tonic::transport::Server::builder()
        .add_service(SearchServer::new(Service {
            index: Arc::new(index),
            instance: format!(
                "{}-{}",
                std::process::id(),
                std::time::SystemTime::now()
                    .duration_since(std::time::UNIX_EPOCH)
                    .map(|d| d.as_nanos())
                    .unwrap_or(0)
            ),
        }))
        .serve_with_shutdown(addr, async {
            let _ = tokio::signal::ctrl_c().await;
            log("INFO", "search останавливается");
        })
        .await?;
    Ok(())
}
