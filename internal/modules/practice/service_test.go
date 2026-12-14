package practice

import "testing"

func validWriteRequest() WriteRequest {
	return WriteRequest{CourseID: "course", Title: "Kuis latihan", Position: 1, MaxAttempts: 3, Questions: []QuestionInput{{Prompt: "Berapa hasil 2 + 2?", Points: 2, Explanation: "Dua ditambah dua sama dengan empat.", Options: []OptionInput{{Content: "3"}, {Content: "4", IsCorrect: true}}}}}
}

func TestValidateWriteRequiresExactlyOneCorrectOption(t *testing.T) {
	request := validWriteRequest()
	if err := validateWrite(request); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}

	request.Questions[0].Options[0].IsCorrect = true
	if err := validateWrite(request); err == nil {
		t.Fatal("multiple correct options were accepted")
	}
}

func TestToQuizResponseHidesAnswerKeyUntilRequested(t *testing.T) {
	correct := true
	quiz := quizRow{Quiz: Quiz{ID: "quiz", CourseID: "course", Title: "Latihan", Questions: []QuizQuestion{{ID: "q1", Prompt: "Pertanyaan", Explanation: "Pembahasan", Points: 1, Position: 1, Options: []QuizOption{{ID: "o1", Content: "A", IsCorrect: correct, Position: 1}}}}}, HasOpenAttempt: true}
	studentView := toQuizResponse(quiz, false)
	if !studentView.HasOpenAttempt {
		t.Fatal("open attempt status was not included in the quiz view")
	}
	if studentView.Questions[0].Options[0].IsCorrect != nil {
		t.Fatal("answer key was exposed to the student view")
	}
	if studentView.Questions[0].Explanation != nil {
		t.Fatal("explanation was exposed before submission")
	}
	teacherView := toQuizResponse(quiz, true)
	if teacherView.Questions[0].Options[0].IsCorrect == nil || !*teacherView.Questions[0].Options[0].IsCorrect {
		t.Fatal("teacher answer key was not included")
	}
	if teacherView.Questions[0].Explanation == nil || *teacherView.Questions[0].Explanation != "Pembahasan" {
		t.Fatal("teacher explanation was not included")
	}
}

func TestNormalizeAnswersRejectsDuplicateQuestions(t *testing.T) {
	_, err := normalizeAnswers([]AnswerInput{{QuestionID: "q1", SelectedOptionID: "o1"}, {QuestionID: "q1", SelectedOptionID: "o2"}})
	if err == nil {
		t.Fatal("duplicate answers for one question were accepted")
	}
}
