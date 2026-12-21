package main

import (
	"fmt"
	"strconv"

	"dziennik-interwalow-go/internal/journal"
)

// AI classification round-trip: request pages, preview, apply, undo.

func (m *Model) rebuildAIPageOptions() {
	prior := m.aiPage
	opts := []aiPageOption{}
	n := len(m.state().Entries)
	for i := 0; i < n; i += journal.BatchSize {
		end := i + journal.BatchSize
		if end > n {
			end = n
		}
		opts = append(opts, aiPageOption{
			Value: strconv.Itoa(i / journal.BatchSize),
			Label: fmt.Sprintf("%d–%d", i+1, end),
		})
	}
	if len(opts) > 1 {
		opts = append([]aiPageOption{{Value: "-1", Label: "Cała historia · najpierw wspólny słownik"}}, opts...)
	}
	m.aiPageOptions = opts
	m.aiPage = prior
	found := false
	for _, o := range opts {
		if o.Value == prior {
			found = true
			break
		}
	}
	if !found {
		if len(opts) > 0 {
			m.aiPage = opts[0].Value
		} else {
			m.aiPage = ""
		}
	}
}

func (m *Model) aiPageChanged(v string) {
	m.aiPage = v
	m.clearAIPreview()
	m.dispatch("analysis")
}

func (m *Model) prepareAI() {
	st := m.state()
	rev := st.Revision
	pageStr := m.aiPage
	page, err := strconv.Atoi(pageStr)
	if err != nil {
		page = 0
	}
	reqJSON, batch, err := journal.MakeRequest(st, page, m.deps)
	if err != nil {
		m.setAnalysisStatus(err.Error())
		m.dispatch("analysis")
		return
	}
	if rev != m.state().Revision || pageStr != m.aiPage || !m.analysisOpen {
		m.setAnalysisStatus("Przygotuj aktualną partię.")
		m.dispatch("analysis")
		return
	}
	b := batch
	m.aiPendingBatch = &b
	m.aiRequestRevision = rev
	m.aiRequestText = reqJSON
	m.aiRequestPanelOpen = true
	m.dispatch("analysis")
	m.deferAfterRender("analysis", func() { setInputValueByID("requestText", reqJSON) })
}

func (m *Model) downloadBatchClick() {
	if m.aiPendingBatch == nil {
		return
	}
	batch := *m.aiPendingBatch
	reqText := m.aiRequestText
	rev := m.aiRequestRevision
	m.withLock(func() {
		if m.analysisRevisionStale(rev) {
			return
		}
		coll := m.store.State.Collections
		coll.AI = append(coll.AI, batch)
		m.saveAnalysisCollections(coll, func() {
			// reqText was captured before the commit cleared the preview.
			downloadJSONFile(reqText, "klastry-zadanie", m.now())
			m.setAnalysisStatus("Zapisano partię. Wczytaj odpowiedź swojego modelu.")
		})
	})
}

func (m *Model) previewAI(text string) {
	pending := m.aiPendingBatch
	m.clearAIPreview()
	rev := m.state().Revision
	num := m.previewNumber
	var review *journal.ReviewResult
	var err error
	if pending != nil {
		review, err = journal.ReviewResponseForBatch(m.state(), *pending, text)
	} else {
		review, err = journal.ReviewResponse(m.state(), text)
	}
	if err != nil {
		m.setAnalysisStatus(err.Error())
		m.dispatch("analysis")
		return
	}
	if num != m.previewNumber {
		return
	}
	if m.state().Revision != rev || !m.analysisOpen {
		m.setAnalysisStatus("Dane zmieniły się. Powtórz podgląd.")
		m.dispatch("analysis")
		return
	}
	m.aiReview = review
	m.aiReviewRevision = rev
	m.aiChoices = map[string]string{}
	for _, cand := range review.Candidates {
		if cand.Blocked == "" {
			m.aiChoices[cand.Cluster.ID] = "accept"
		}
	}
	for _, row := range review.Rows {
		if row.Blocked == "" {
			m.aiChoices[row.Proposal.EntryID] = "accept"
		}
	}
	m.setAnalysisStatus(fmt.Sprintf("Pozycje do decyzji: %d", len(m.aiChoices)))
	m.dispatch("analysis")
}

func (m *Model) reviewAIClick() {
	text := inputValueByID("aiText")
	if text == "" {
		text = m.aiText
	}
	m.previewAI(text)
}

func (m *Model) aiFileChanged() {
	readFileByID("aiFile", func(text string, size int, ok bool) {
		if !ok {
			return
		}
		if size > 4000000 {
			m.setAnalysisStatus("Maksymalny rozmiar odpowiedzi to 4 MB.")
			m.dispatch("analysis")
			return
		}
		m.previewAI(text)
	})
}

func (m *Model) applyAIClick() {
	if m.aiReview == nil {
		return
	}
	review := m.aiReview
	choices := map[string]string{}
	for k, v := range m.aiChoices {
		choices[k] = v
	}
	rev := m.aiReviewRevision
	m.withLock(func() {
		if m.analysisRevisionStale(rev) {
			return
		}
		tmp := m.state()
		tmp.Collections = m.store.State.Collections
		nextColl, err := journal.ApplyReview(tmp, review, choices, m.deps)
		if err != nil {
			m.showErrorText("Nie udało się wykonać zapisu. " + err.Error())
			return
		}
		m.saveAnalysisCollections(nextColl, func() {
			m.setAnalysisStatus("Zapisano decyzje.")
		})
	})
}

func (m *Model) undoBatchClick(batchID string) {
	st := m.state()
	var batch *journal.Batch
	for i := range st.Collections.AI {
		if st.Collections.AI[i].ID == batchID {
			b := st.Collections.AI[i]
			batch = &b
			break
		}
	}
	if batch == nil {
		return
	}
	rev := st.Revision
	m.withLock(func() {
		if m.analysisRevisionStale(rev) {
			return
		}
		nextColl := journal.UndoBatch(m.store.State.Collections, *batch, m.deps)
		m.saveAnalysisCollections(nextColl, func() {
			m.setAnalysisStatus("Cofnięto decyzje tej partii.")
		})
	})
}

func (m *Model) decisionsExportClick() {
	at := m.now()
	downloadJSONFile(journal.EncodeDecisions(m.state(), at), "decyzje-klastrow", at)
}
