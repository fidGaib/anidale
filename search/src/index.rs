//! Индекс tantivy и разбор запроса.
//!
//! У документа два текстовых поля:
//!   text  — заголовок и текст, разбитые на слова: нижний регистр, ё → е, русский стеммер
//!           («персонажи» и «персонажа» дают одно слово «персонаж»);
//!   grams — только заголовок, нарезанный на кусочки по 2–3 буквы: так «0001» находит логин «lt_00001»,
//!           как прежний поиск по подстроке.
//! Каждое слово запроса должно найтись хотя бы одним способом: точная словоформа, начало слова
//! (поиск по мере набора), слово с опечаткой или подстрока заголовка.

use std::path::Path;
use std::sync::Mutex;

use tantivy::collector::{Count, TopDocs};
use tantivy::directory::MmapDirectory;
use tantivy::query::{BooleanQuery, BoostQuery, FuzzyTermQuery, Occur, Query, TermQuery};
use tantivy::schema::{
    Field, IndexRecordOption, Schema, TextFieldIndexing, TextOptions, Value, FAST, INDEXED, STORED,
    STRING,
};
use tantivy::tokenizer::{
    Language, LowerCaser, NgramTokenizer, RemoveLongFilter, SimpleTokenizer, Stemmer, TextAnalyzer,
    Token, TokenFilter, TokenStream, Tokenizer,
};
use tantivy::{doc, Index, IndexReader, IndexWriter, ReloadPolicy, TantivyDocument, Term};

/// Виды документов. Другие не принимаются, чтобы опечатка в Go-сервере не плодила мусор в индексе.
pub const KINDS: [&str; 5] = ["user", "post", "music", "community", "anime"];
pub const MAX_LIMIT: usize = 1000;
const MAX_WORDS: usize = 8;
const WRITER_HEAP: usize = 50_000_000;
/// Слова длиннее отбрасываются (мусор вроде ссылок). Предел в байтах: кириллическая буква — два байта.
const MAX_TOKEN_BYTES: usize = 100;
/// Версия правил разбора текста. Индекс другой версии удаляется при запуске, и Go-сервер,
/// увидев пустой индекс, переиндексирует всё: так смена анализатора не оставляет старые токены.
const INDEX_VERSION: &str = "3";
/// Надбавка к оценке за подстроку заголовка: «lt_00001» по запросу «0001» выше похожих слов в тексте.
const SUBSTRING_BONUS: f32 = 100.0;

#[derive(Debug)]
pub enum Error {
    BadRequest(String),
    Internal(String),
}

impl From<tantivy::TantivyError> for Error {
    fn from(e: tantivy::TantivyError) -> Self {
        Error::Internal(e.to_string())
    }
}

pub struct Doc {
    pub kind: String,
    pub id: u64,
    pub title: String,
    pub body: String,
}

struct Fields {
    kind: Field,
    key: Field,
    id: Field,
    text: Field,
    grams: Field,
    /// Заголовок в нижнем регистре: по нему проверяется подстрока.
    title: Field,
}

pub struct SearchIndex {
    reader: IndexReader,
    writer: Mutex<IndexWriter>,
    f: Fields,
}

fn schema() -> (Schema, Fields) {
    let mut b = Schema::builder();
    let kind = b.add_text_field("kind", STRING);
    let key = b.add_text_field("key", STRING);
    let id = b.add_u64_field("id", INDEXED | STORED | FAST);
    let text = b.add_text_field(
        "text",
        TextOptions::default().set_indexing_options(
            TextFieldIndexing::default()
                .set_tokenizer("ru")
                .set_index_option(IndexRecordOption::WithFreqsAndPositions),
        ),
    );
    let grams = b.add_text_field(
        "grams",
        TextOptions::default().set_indexing_options(
            TextFieldIndexing::default()
                .set_tokenizer("grams")
                .set_index_option(IndexRecordOption::WithFreqs),
        ),
    );
    let title = b.add_text_field("title", STORED);
    (
        b.build(),
        Fields {
            kind,
            key,
            id,
            text,
            grams,
            title,
        },
    )
}

/// ё → е: в запросах и текстах букву пишут через раз.
#[derive(Clone)]
struct YoFilter;

impl TokenFilter for YoFilter {
    type Tokenizer<T: Tokenizer> = YoTokenizer<T>;
    fn transform<T: Tokenizer>(self, tokenizer: T) -> YoTokenizer<T> {
        YoTokenizer(tokenizer)
    }
}

#[derive(Clone)]
struct YoTokenizer<T>(T);

impl<T: Tokenizer> Tokenizer for YoTokenizer<T> {
    type TokenStream<'a> = YoStream<T::TokenStream<'a>>;
    fn token_stream<'a>(&'a mut self, text: &'a str) -> Self::TokenStream<'a> {
        YoStream(self.0.token_stream(text))
    }
}

struct YoStream<S>(S);

impl<S: TokenStream> TokenStream for YoStream<S> {
    fn advance(&mut self) -> bool {
        if !self.0.advance() {
            return false;
        }
        let token = self.0.token_mut();
        if token.text.contains('ё') {
            token.text = token.text.replace('ё', "е");
        }
        true
    }
    fn token(&self) -> &Token {
        self.0.token()
    }
    fn token_mut(&mut self) -> &mut Token {
        self.0.token_mut()
    }
}

fn words_analyzer(stem: bool) -> TextAnalyzer {
    let base = TextAnalyzer::builder(SimpleTokenizer::default())
        .filter(RemoveLongFilter::limit(MAX_TOKEN_BYTES))
        .filter(LowerCaser)
        .filter(YoFilter);
    if stem {
        base.filter(Stemmer::new(Language::Russian)).build()
    } else {
        base.build()
    }
}

fn grams_analyzer() -> TextAnalyzer {
    TextAnalyzer::builder(NgramTokenizer::new(2, 3, false).expect("размеры n-грамм"))
        .filter(LowerCaser)
        .filter(YoFilter)
        .build()
}

/// Нижний регистр и ё → е, как у анализаторов.
fn normalize(text: &str) -> String {
    text.to_lowercase().replace('ё', "е")
}

fn tokens(analyzer: &mut TextAnalyzer, text: &str) -> Vec<String> {
    let mut out = Vec::new();
    let mut stream = analyzer.token_stream(text);
    while stream.advance() {
        out.push(stream.token().text.clone());
    }
    out
}

fn check_kind(kind: &str) -> Result<(), Error> {
    if KINDS.contains(&kind) {
        Ok(())
    } else {
        Err(Error::BadRequest(format!(
            "неизвестный вид документа: {kind}"
        )))
    }
}

impl SearchIndex {
    /// Открывает индекс в каталоге или создаёт новый. Индекс со старой схемой удаляется:
    /// Go-сервер увидит пустой индекс и переиндексирует всё сам.
    pub fn open(dir: &Path) -> Result<Self, Error> {
        let version_file = dir.join("anidale-version");
        if dir.exists()
            && std::fs::read_to_string(&version_file).ok().as_deref() != Some(INDEX_VERSION)
        {
            std::fs::remove_dir_all(dir).map_err(|e| Error::Internal(e.to_string()))?;
        }
        std::fs::create_dir_all(dir).map_err(|e| Error::Internal(e.to_string()))?;
        std::fs::write(&version_file, INDEX_VERSION).map_err(|e| Error::Internal(e.to_string()))?;
        let (schema, f) = schema();
        let open = || -> tantivy::Result<Index> {
            Index::open_or_create(MmapDirectory::open(dir)?, schema.clone())
        };
        let index = match open() {
            Ok(index) => index,
            Err(tantivy::TantivyError::SchemaError(_)) => {
                std::fs::remove_dir_all(dir).map_err(|e| Error::Internal(e.to_string()))?;
                std::fs::create_dir_all(dir).map_err(|e| Error::Internal(e.to_string()))?;
                std::fs::write(&version_file, INDEX_VERSION)
                    .map_err(|e| Error::Internal(e.to_string()))?;
                open()?
            }
            Err(e) => return Err(e.into()),
        };
        index.tokenizers().register("ru", words_analyzer(true));
        index.tokenizers().register("grams", grams_analyzer());
        let writer = index.writer(WRITER_HEAP)?;
        let reader = index
            .reader_builder()
            .reload_policy(ReloadPolicy::Manual)
            .try_into()?;
        Ok(SearchIndex {
            reader,
            writer: Mutex::new(writer),
            f,
        })
    }

    fn key(kind: &str, id: u64) -> String {
        format!("{kind}:{id}")
    }

    /// Изменения видны поиску сразу после вызова.
    fn commit(&self, writer: &mut IndexWriter) -> Result<(), Error> {
        writer.commit()?;
        self.reader.reload()?;
        Ok(())
    }

    pub fn upsert(&self, docs: Vec<Doc>) -> Result<(), Error> {
        for d in &docs {
            check_kind(&d.kind)?;
        }
        let mut writer = self
            .writer
            .lock()
            .map_err(|_| Error::Internal("сбой записи".into()))?;
        for d in docs {
            let key = Self::key(&d.kind, d.id);
            writer.delete_term(Term::from_field_text(self.f.key, &key));
            writer.add_document(doc!(
                self.f.kind => d.kind,
                self.f.key => key,
                self.f.id => d.id,
                self.f.text => format!("{}\n{}", d.title, d.body),
                self.f.title => normalize(&d.title),
                self.f.grams => d.title,
            ))?;
        }
        self.commit(&mut writer)
    }

    pub fn delete(&self, kind: &str, ids: &[u64]) -> Result<(), Error> {
        check_kind(kind)?;
        let mut writer = self
            .writer
            .lock()
            .map_err(|_| Error::Internal("сбой записи".into()))?;
        for &id in ids {
            writer.delete_term(Term::from_field_text(self.f.key, &Self::key(kind, id)));
        }
        self.commit(&mut writer)
    }

    pub fn clear(&self, kind: &str) -> Result<(), Error> {
        check_kind(kind)?;
        let mut writer = self
            .writer
            .lock()
            .map_err(|_| Error::Internal("сбой записи".into()))?;
        writer.delete_term(Term::from_field_text(self.f.kind, kind));
        self.commit(&mut writer)
    }

    pub fn count(&self, kind: &str) -> Result<u64, Error> {
        let searcher = self.reader.searcher();
        let query = TermQuery::new(
            Term::from_field_text(self.f.kind, kind),
            IndexRecordOption::Basic,
        );
        Ok(searcher.search(&query, &Count)? as u64)
    }

    fn kind_clause(&self, kind: &str) -> (Occur, Box<dyn Query>) {
        (
            Occur::Must,
            Box::new(TermQuery::new(
                Term::from_field_text(self.f.kind, kind),
                IndexRecordOption::Basic,
            )),
        )
    }

    /// Поиск по словам текста: каждое слово — точной словоформой, началом слова или с опечаткой.
    fn words_query(&self, kind: &str, words: &[String]) -> Box<dyn Query> {
        let mut stemmed = words_analyzer(true);
        let mut must = vec![self.kind_clause(kind)];
        for word in words {
            let stem = tokens(&mut stemmed, word)
                .into_iter()
                .next()
                .unwrap_or_else(|| word.clone());
            let term = Term::from_field_text(self.f.text, &stem);
            let mut variants: Vec<(Occur, Box<dyn Query>)> = vec![
                // Точная словоформа ценится выше всего
                (
                    Occur::Should,
                    Box::new(BoostQuery::new(
                        Box::new(TermQuery::new(term.clone(), IndexRecordOption::WithFreqs)),
                        3.0,
                    )),
                ),
                // Начало слова: поиск по мере набора
                (
                    Occur::Should,
                    Box::new(BoostQuery::new(
                        Box::new(FuzzyTermQuery::new_prefix(term.clone(), 0, true)),
                        2.0,
                    )),
                ),
            ];
            // Опечатки — только в словах: в номерах и логинах «0000» не должно находить «00010».
            // Одна на слово от 4 букв, две — от 8
            let len = stem.chars().count();
            if len >= 4 && !stem.chars().any(|c| c.is_ascii_digit()) {
                let distance = if len >= 8 { 2 } else { 1 };
                variants.push((
                    Occur::Should,
                    Box::new(FuzzyTermQuery::new(term, distance, true)),
                ));
            }
            must.push((Occur::Must, Box::new(BooleanQuery::new(variants))));
        }
        Box::new(BooleanQuery::new(must))
    }

    /// Кандидаты для поиска по подстроке заголовка: все кусочки по 3 буквы каждого слова
    /// (у слова из двух букв — оно само). None — в запросе есть слово из одной буквы.
    fn substring_candidates(&self, kind: &str, words: &[String]) -> Option<Box<dyn Query>> {
        let mut grams = grams_analyzer();
        let mut must = vec![self.kind_clause(kind)];
        for word in words {
            let size = word.chars().count().min(3);
            if size < 2 {
                return None;
            }
            for g in tokens(&mut grams, word) {
                if g.chars().count() == size {
                    must.push((
                        Occur::Must,
                        Box::new(TermQuery::new(
                            Term::from_field_text(self.f.grams, &g),
                            IndexRecordOption::Basic,
                        )),
                    ));
                }
            }
        }
        Some(Box::new(BooleanQuery::new(must)))
    }

    /// id документов вида, самые подходящие первыми; при равной оценке — новые (больший id) выше.
    ///
    /// Два прохода: по словам текста и по подстроке заголовка. Кусочки по 3 буквы не знают своего
    /// места в слове, поэтому кандидатов второго прохода проверяем по сохранённому заголовку —
    /// как прежний поиск ILIKE: «lt_0000» находит lt_00001…lt_00009, но не lt_00010.
    /// Совпадение подстроки заголовка ценится выше совпадения по словам.
    pub fn query(&self, kind: &str, text: &str, limit: usize) -> Result<Vec<u64>, Error> {
        check_kind(kind)?;
        let mut plain = words_analyzer(false);
        let words: Vec<String> = tokens(&mut plain, text)
            .into_iter()
            .take(MAX_WORDS)
            .collect();
        if words.is_empty() {
            return Ok(Vec::new());
        }
        let searcher = self.reader.searcher();
        let limit = limit.clamp(1, MAX_LIMIT);
        let mut scores: std::collections::HashMap<u64, f32> = std::collections::HashMap::new();

        let top = searcher.search(
            &self.words_query(kind, &words),
            &TopDocs::with_limit(limit).order_by_score(),
        )?;
        for (score, address) in top {
            let doc: TantivyDocument = searcher.doc(address)?;
            if let Some(id) = doc.get_first(self.f.id).and_then(|v| v.as_u64()) {
                scores.insert(id, score);
            }
        }

        if let Some(candidates) = self.substring_candidates(kind, &words) {
            let top = searcher.search(
                &candidates,
                &TopDocs::with_limit(limit * 3).order_by_score(),
            )?;
            for (score, address) in top {
                let doc: TantivyDocument = searcher.doc(address)?;
                let title = doc
                    .get_first(self.f.title)
                    .and_then(|v| v.as_str())
                    .unwrap_or_default();
                if !words.iter().all(|w| title.contains(w.as_str())) {
                    continue;
                }
                if let Some(id) = doc.get_first(self.f.id).and_then(|v| v.as_u64()) {
                    let boosted = SUBSTRING_BONUS + score;
                    let entry = scores.entry(id).or_insert(0.0);
                    *entry = entry.max(boosted);
                }
            }
        }

        let mut hits: Vec<(f32, u64)> = scores.into_iter().map(|(id, s)| (s, id)).collect();
        hits.sort_by(|a, b| b.0.total_cmp(&a.0).then(b.1.cmp(&a.1)));
        hits.truncate(limit);
        Ok(hits.into_iter().map(|(_, id)| id).collect())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    fn index() -> (SearchIndex, std::path::PathBuf) {
        let dir = std::env::temp_dir()
            .join(format!("search-test-{}", std::process::id()))
            .join(format!("{:?}", std::thread::current().id()).replace(['(', ')'], ""));
        let _ = std::fs::remove_dir_all(&dir);
        (SearchIndex::open(&dir).unwrap(), dir)
    }

    fn d(kind: &str, id: u64, title: &str, body: &str) -> Doc {
        Doc {
            kind: kind.into(),
            id,
            title: title.into(),
            body: body.into(),
        }
    }

    #[test]
    fn finds_word_forms_typos_prefixes_and_substrings() {
        let (ix, dir) = index();
        ix.upsert(vec![
            d("post", 1, "", "Новые персонажи появятся в следующем сезоне"),
            d("post", 2, "", "Обзор музыки из аниме"),
            d("user", 3, "lt_00001", ""),
            d("user", 4, "Наруто", ""),
            d("anime", 5, "Магический исследователь", "Magical Explorer"),
            d("post", 6, "", "Проверка квазиуникальныйтермин поиска"),
        ])
        .unwrap();
        // длинное русское слово (больше 40 байт) не теряется
        assert_eq!(ix.query("post", "квазиуникальныйтермин", 10).unwrap(), [6]);
        // словоформа
        assert_eq!(ix.query("post", "персонажа", 10).unwrap(), [1]);
        // опечатка
        assert_eq!(ix.query("post", "пресонажи", 10).unwrap(), [1]);
        // начало слова при наборе
        assert_eq!(ix.query("post", "муз", 10).unwrap(), [2]);
        // подстрока логина, как прежний ILIKE
        assert_eq!(ix.query("user", "0001", 10).unwrap(), [3]);
        ix.upsert(vec![
            d("user", 7, "lt_00010", ""),
            d("user", 8, "lt_00002", ""),
        ])
        .unwrap();
        assert_eq!(ix.query("user", "lt_0000", 10).unwrap(), [8, 3]);
        // регистр и вид документа
        assert_eq!(ix.query("user", "НАРУТО", 10).unwrap(), [4]);
        assert!(ix.query("post", "наруто", 10).unwrap().is_empty());
        // оригинальное название и несколько слов сразу
        assert_eq!(ix.query("anime", "magical", 10).unwrap(), [5]);
        assert_eq!(ix.query("anime", "магический explorer", 10).unwrap(), [5]);
        assert!(ix.query("anime", "магический шеф", 10).unwrap().is_empty());
        drop(ix);
        let _ = std::fs::remove_dir_all(dir);
    }

    #[test]
    fn replaces_deletes_and_clears() {
        let (ix, dir) = index();
        ix.upsert(vec![
            d("music", 1, "Ёлка", "исполнитель"),
            d("music", 2, "Песня", ""),
        ])
        .unwrap();
        assert_eq!(ix.query("music", "елка", 10).unwrap(), [1]);
        ix.upsert(vec![d("music", 1, "Другое", "")]).unwrap();
        assert!(ix.query("music", "елка", 10).unwrap().is_empty());
        assert_eq!(ix.count("music").unwrap(), 2);
        ix.delete("music", &[2]).unwrap();
        assert_eq!(ix.count("music").unwrap(), 1);
        ix.clear("music").unwrap();
        assert_eq!(ix.count("music").unwrap(), 0);
        assert!(matches!(
            ix.upsert(vec![d("nope", 1, "", "")]),
            Err(Error::BadRequest(_))
        ));
        drop(ix);
        let _ = std::fs::remove_dir_all(dir);
    }
}
